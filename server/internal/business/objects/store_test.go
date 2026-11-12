package objects

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// A bucket that keeps its objects in a directory.
//
// It is an S3 gateway in the smallest useful sense — path-style PUT, GET and DELETE, no signatures —
// because that is the shape of what a local deployment runs (`docker compose up -d s3`: Versity's
// gateway over a folder) and what these tests need in order to be about this code rather than about a
// vendor. Signing is the SDK's; what is asserted here is that the bytes this side hands over come back
// byte for byte and that nothing is left behind when a row goes.
type localGateway struct {
	root   string
	mu     sync.Mutex
	bucket string
}

func newLocalGateway(t *testing.T, bucket string) (*localGateway, string) {
	t.Helper()
	gateway := &localGateway{root: t.TempDir(), bucket: bucket}
	server := httptest.NewServer(gateway)
	t.Cleanup(server.Close)
	return gateway, server.URL
}

func (g *localGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/"+g.bucket+"/")
	if key == "" || key == r.URL.Path {
		http.Error(w, "no such bucket", http.StatusNotFound)
		return
	}
	path := filepath.Join(g.root, filepath.FromSlash(key))
	g.mu.Lock()
	defer g.mu.Unlock()
	switch r.Method {
	case http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		body, err := os.ReadFile(path)
		if err != nil {
			http.Error(w, "no such key", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(body)
	case http.MethodDelete:
		_ = os.Remove(path)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unsupported", http.StatusMethodNotAllowed)
	}
}

// keyOf is what the row says its bytes are called. The layout is the bucket's business, so a test
// that hard-coded a path would be asserting a decision made twice.
func keyOf(t *testing.T, db *sql.DB, ctx context.Context, id string) string {
	t.Helper()
	var key string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(storage_key, '') FROM objects WHERE id = $1`,
		id).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if key == "" {
		t.Fatalf("object %s says nothing about where its bytes are", id)
	}
	return key
}

// where is the file a key was stored as, for the assertions that are about the filesystem rather
// than about the answer.
func (g *localGateway) where(key string) string {
	return filepath.Join(g.root, filepath.FromSlash(key))
}

// A key is the deployment's prefix, then whose it is, then what produced it, then the id: two of
// those segments exist so that a lifecycle rule and a policy can name a group of objects at all.
func TestAnObjectsKeyIsItsPrefixItsScopeItsKindItsShardAndItsId(t *testing.T) {
	for _, one := range []struct {
		prefix, scope, kind, id string
		want                    string
	}{
		{"", "u/9a5b", "upload", "abcdef", "u/9a5b/upload/ab/abcdef"},
		{"objects/", "u/9a5b", "upload", "abcdef", "objects/u/9a5b/upload/ab/abcdef"},
		{"/objects//", "g/3f1c", "dataset_ask", "3f1c-9a52", "objects/g/3f1c/dataset_ask/3f/3f1c-9a52"},
		{"a/b", "u/9a5b", "upload", "abcdef", "a/b/u/9a5b/upload/ab/abcdef"},
		// A kind or a scope is not a way out of the bucket: the components are names, and `..` is
		// not one.
		{"", "u/../../etc", "passwd", "abcdef", "u/etc/passwd/ab/abcdef"},
		{"", "u/9a5b", "", "abcdef", "u/9a5b/ab/abcdef"},
	} {
		if got := (S3Config{Prefix: one.prefix}).Key(one.scope, one.kind, one.id); got != one.want {
			t.Errorf("prefix %q, scope %q, kind %q gave %q, want %q",
				one.prefix, one.scope, one.kind, got, one.want)
		}
	}
}

// The three calls this domain makes, against a gateway over a directory: written, read back byte for
// byte, and gone — and the file with it.
func TestABucketRoundTripsThroughAGateway(t *testing.T) {
	gateway, endpoint := newLocalGateway(t, "facetivo-objects")
	bucket, err := NewS3Bucket(context.Background(), S3Config{
		Bucket:    "facetivo-objects",
		Region:    "us-east-1",
		Endpoint:  endpoint,
		Prefix:    "objects/",
		AccessKey: "local",
		SecretKey: "local-secret",
	})
	if err != nil {
		t.Fatal(err)
	}

	body := []byte{0x89, 'P', 'N', 'G', 0x00, 0xff, 0xfe}
	key := "objects/" + "3f1c9a52"
	if err := bucket.Put(context.Background(), key, body, "image/png"); err != nil {
		t.Fatalf("put: %v", err)
	}
	// On disk, where the gateway put it: this is the part a bucket shares with a filesystem.
	if stored, err := os.ReadFile(gateway.where(key)); err != nil || string(stored) != string(body) {
		t.Fatalf("the gateway kept %q (%v), want the bytes that were put", stored, err)
	}

	back, err := bucket.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(back) != string(body) {
		t.Fatalf("got %q back, want %q", back, body)
	}

	if err := bucket.Delete(context.Background(), []string{key}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(gateway.where(key)); !os.IsNotExist(err) {
		t.Fatalf("the file survived the delete: %v", err)
	}
	if _, err := bucket.Get(context.Background(), key); err == nil {
		t.Fatal("a deleted key was read back")
	}
}

// A row written while the bucket is in use says so, and the database holds no copy of the bytes: one
// place, or the other.
func TestAnObjectSaysItsBytesAreInTheBucket(t *testing.T) {
	db, ctx := scratch(t)
	gateway, endpoint := newLocalGateway(t, "facetivo-objects")
	bucket, err := NewS3Bucket(ctx, S3Config{
		Bucket:    "facetivo-objects",
		Endpoint:  endpoint,
		AccessKey: "local",
		SecretKey: "local-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db).Storing(bucket, 1)
	owner := ownerOf(t, db, ctx)

	item, err := repo.Create(ctx, CreateParams{
		OwnerID:     owner,
		Kind:        KindUpload,
		ContentType: "image/png",
		Body:        []byte("pretend png"),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = repo.Delete(context.Background(), item.ID) })

	if item.Storage != InBucket {
		t.Fatalf("storage = %q, want %q", item.Storage, InBucket)
	}
	key := keyOf(t, db, ctx, item.ID)
	// A person's upload: their own directory, then the kind, then a shard, then the id.
	shard := strings.ReplaceAll(item.ID, "-", "")[:2]
	if want := "u/" + owner + "/upload/" + shard + "/" + item.ID; key != want {
		t.Fatalf("key = %q, want %q", key, want)
	}
	if _, err := os.Stat(gateway.where(key)); err != nil {
		t.Fatalf("the bytes are not in the bucket: %v", err)
	}
	var held int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(length(body), 0) FROM objects WHERE id = $1`,
		item.ID).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if held != 0 {
		t.Fatalf("the row also holds %d bytes, want none", held)
	}

	back, err := repo.Body(ctx, item.ID)
	if err != nil {
		t.Fatalf("body: %v", err)
	}
	if string(back) != "pretend png" {
		t.Fatalf("body = %q", back)
	}

	if err := repo.Delete(ctx, item.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(gateway.where(key)); !os.IsNotExist(err) {
		t.Fatalf("the bytes outlived the row: %v", err)
	}
}

// One table, two places: what fits stays in the row and what does not goes to the bucket, and both
// are read back the same way. This is the whole point of the threshold — a chart's rows and a
// screenshot are both objects, and they are not the same size.
func TestASmallObjectStaysInItsRowAndALargeOneGoesToTheBucket(t *testing.T) {
	db, ctx := scratch(t)
	gateway, endpoint := newLocalGateway(t, "facetivo-objects")
	bucket, err := NewS3Bucket(ctx, S3Config{
		Bucket: "facetivo-objects", Endpoint: endpoint,
		AccessKey: "local", SecretKey: "local-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	const threshold = 1024
	repo := NewRepo(db).Storing(bucket, threshold)
	owner := ownerOf(t, db, ctx)

	small, err := repo.Create(ctx, CreateParams{
		OwnerID: owner, Kind: KindUpload, ContentType: "application/json",
		Body: []byte(`{"columns":["k"],"rows":[[1]]}`),
	})
	if err != nil {
		t.Fatalf("create small: %v", err)
	}
	t.Cleanup(func() { _ = repo.Delete(context.Background(), small.ID) })

	largeBody := make([]byte, threshold+1)
	for at := range largeBody {
		largeBody[at] = byte('a' + at%26)
	}
	large, err := repo.Create(ctx, CreateParams{
		OwnerID: owner, Kind: KindUpload, ContentType: "image/png", Body: largeBody,
	})
	if err != nil {
		t.Fatalf("create large: %v", err)
	}
	t.Cleanup(func() { _ = repo.Delete(context.Background(), large.ID) })

	if small.Storage != InDatabase {
		t.Errorf("a small object says %q, want %q", small.Storage, InDatabase)
	}
	if large.Storage != InBucket {
		t.Errorf("a large object says %q, want %q", large.Storage, InBucket)
	}
	if _, err := os.Stat(gateway.where(keyOf(t, db, ctx, large.ID))); err != nil {
		t.Errorf("the large object is not in the bucket: %v", err)
	}

	for _, one := range []struct {
		item *domain.Object
		want []byte
	}{{small, []byte(`{"columns":["k"],"rows":[[1]]}`)}, {large, largeBody}} {
		back, err := repo.Body(ctx, one.item.ID)
		if err != nil {
			t.Fatalf("body of %s: %v", one.item.Storage, err)
		}
		if string(back) != string(one.want) {
			t.Errorf("a %s object read back %d bytes, want %d", one.item.Storage, len(back), len(one.want))
		}
	}
}

// The rule that makes turning a bucket on safe: rows keep their own answer, so a deployment that
// switches reads both kinds without rewriting anything.
func TestARowWrittenBeforeTheBucketIsStillInTheDatabase(t *testing.T) {
	db, ctx := scratch(t)
	_, endpoint := newLocalGateway(t, "facetivo-objects")
	bucket, err := NewS3Bucket(ctx, S3Config{
		Bucket:    "facetivo-objects",
		Endpoint:  endpoint,
		AccessKey: "local",
		SecretKey: "local-secret",
	})
	if err != nil {
		t.Fatal(err)
	}

	before := NewRepo(db)
	owner := ownerOf(t, db, ctx)
	old, err := before.Create(ctx, CreateParams{
		OwnerID: owner, Kind: KindUpload, ContentType: "text/plain", Body: []byte("in the row"),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = before.Delete(context.Background(), old.ID) })

	// The same repository, now writing to a bucket: the old row says `postgres` and is still read.
	switched := NewRepo(db).Storing(bucket, 1)
	back, err := switched.Body(ctx, old.ID)
	if err != nil {
		t.Fatalf("reading a row written before the switch: %v", err)
	}
	if string(back) != "in the row" {
		t.Fatalf("body = %q", back)
	}
	if err := switched.Delete(ctx, old.ID); err != nil {
		t.Fatalf("deleting a row written before the switch: %v", err)
	}
}

// A row whose bytes are gone is a failure, not an empty answer: "" is a body somebody could have
// stored on purpose.
func TestAMissingBucketObjectIsAnError(t *testing.T) {
	db, ctx := scratch(t)
	gateway, endpoint := newLocalGateway(t, "facetivo-objects")
	bucket, err := NewS3Bucket(ctx, S3Config{
		Bucket: "facetivo-objects", Endpoint: endpoint,
		AccessKey: "local", SecretKey: "local-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db).Storing(bucket, 1)
	owner := ownerOf(t, db, ctx)
	item, err := repo.Create(ctx, CreateParams{
		OwnerID: owner, Kind: KindUpload, ContentType: "text/plain", Body: []byte("here"),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = repo.Delete(context.Background(), item.ID) })

	if err := os.Remove(gateway.where(keyOf(t, db, ctx, item.ID))); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Body(ctx, item.ID); err == nil {
		t.Fatal("a row whose object is gone answered with bytes anyway")
	}
}

// Two bytes, two places: what a sweep is for is the row, and the object goes with it.
func TestASweptRowTakesItsObjectWithIt(t *testing.T) {
	db, ctx := scratch(t)
	gateway, endpoint := newLocalGateway(t, "facetivo-objects")
	bucket, err := NewS3Bucket(ctx, S3Config{
		Bucket: "facetivo-objects", Endpoint: endpoint,
		AccessKey: "local", SecretKey: "local-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db).Storing(bucket, 1)
	owner := ownerOf(t, db, ctx)
	item, err := repo.Create(ctx, CreateParams{
		OwnerID: owner, Kind: KindUpload, ContentType: "text/plain", Body: []byte("orphan"),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Marked as lost a week ago, which is what the sweep collects.
	if _, err := db.ExecContext(ctx,
		`UPDATE objects SET orphaned_at = now() - interval '8 days' WHERE id = $1`, item.ID); err != nil {
		t.Fatal(err)
	}
	key := keyOf(t, db, ctx, item.ID)
	swept, err := repo.SweepOrphans(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if swept == 0 {
		t.Fatal("nothing was swept")
	}
	if _, err := os.Stat(gateway.where(key)); !os.IsNotExist(err) {
		t.Fatalf("the swept row left its bytes behind: %v", err)
	}
}

// What a deployment on AWS has to say about regions: nothing. The client asks the chain, and the
// chain answers from the environment, the profile or the instance. A gateway has no such thing to
// ask, so it is the only case that gets a default — and it is also the only case where one is right.
func TestTheRegionIsTheChainsUnlessAGatewayNeedsOne(t *testing.T) {
	for _, one := range []struct {
		name     string
		region   string
		endpoint string
		want     string
	}{
		{"aws, unnamed", "", "", ""},
		{"aws, named", "eu-west-1", "", "eu-west-1"},
		{"a gateway, unnamed", "", "http://127.0.0.1:7070", "us-east-1"},
		{"a gateway, named", "eu-west-1", "http://127.0.0.1:7070", "eu-west-1"},
	} {
		got := (S3Config{Region: one.region, Endpoint: one.endpoint}).region()
		if got != one.want {
			t.Errorf("%s: region %q, want %q", one.name, got, one.want)
		}
	}
}
