package objects

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Where an object's bytes are kept. Both are in use at once: the row holds what fits in it, the
// bucket holds what does not, and every row says which of the two it is. That is what lets a
// deployment turn the bucket on without rewriting what it stored before, and turn it off without
// losing the objects that are already there.
const (
	// InDatabase is the default: the bytes are a column of the row.
	InDatabase = "postgres"
	// InBucket is a bucket that speaks S3: AWS, and the gateways that pretend to be it.
	InBucket = "s3"
)

// DefaultThreshold is where a row stops being the right place for bytes when the deployment did not
// say. A quarter of a megabyte keeps every chart, segment and reply snapshot in the row — where a
// read is one query — and sends pictures and uploads to the bucket.
const DefaultThreshold = 256 << 10

// Bucket is the part of an S3 API this domain uses. Three calls, because an object is three
// things: written once, read whole, and thrown away with its row — and the key, because where a
// bucket puts things is the bucket's own business (a prefix, a folder per tenant).
type Bucket interface {
	// Key is where one object's bytes sit, given who it belongs to and what produced it: an object
	// lives under its space or its owner, then its kind, then its id.
	Key(scope, kind, id string) string
	// Ensure makes the bucket exist, because the ones this is developed against — a gateway over a
	// directory — have no way to create one, and a deployment whose first write fails for that reason
	// has a hidden step in it.
	Ensure(ctx context.Context) error
	Put(ctx context.Context, key string, body []byte, contentType string) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, keys []string) error
}

// S3Config is a bucket and how to reach it.
//
// The fields are the ones a gateway needs as well as the ones AWS needs: an endpoint and a key pair
// are how MinIO is reached locally (or R2, or any gateway over a filesystem), and an empty endpoint
// with no keys is the deployment that runs on a role.
type S3Config struct {
	Bucket    string
	Region    string
	Endpoint  string
	Prefix    string
	AccessKey string
	SecretKey string
}

// Key is the name one object's bytes carry in this bucket:
//
//	<deployment prefix>/<space or person>/<kind>/<shard>/<id>
//
// Three of those segments are there for what happens to a bucket after it is full.
//
// The space and the kind are what a lifecycle rule and a policy can name: "expire uploads after
// ninety days" and "this tenant's bytes" cannot be said over one flat namespace of ids. The same two
// are what keeps a gateway over a filesystem from putting a hundred thousand files in one directory.
//
// The shard is the request rate, which S3 still counts per prefix — a partition supports 3,500 writes
// and 5,500 reads a second, and it adds partitions only after the rate arrives, so a busier tenant
// whose keys all begin the same way waits for that split. Two hex characters off the id give one
// tenant 256 prefixes to spread over, which is what a hot one would otherwise have to wait out. It is
// derived from the id and not random, so the same object is always the same key.
func (c S3Config) Key(scope, kind, id string) string {
	parts := make([]string, 0, 7)
	for _, value := range []string{c.Prefix, scope, kind, shardOf(id), id} {
		parts = append(parts, cleanPath(value)...)
	}
	if len(parts) == 0 {
		return "other"
	}
	return strings.Join(parts, "/")
}

// shardOf is the two characters a key spreads its prefix over, taken off the front of the id. An id
// that carries no hexadecimal — nothing here produces one — lands in a shard of its own rather than
// in a missing segment.
func shardOf(id string) string {
	trimmed := strings.TrimLeft(strings.ReplaceAll(id, "-", ""), ".")
	if len(trimmed) < 2 {
		return "00"
	}
	return trimmed[:2]
}

// cleanPath is a value as the components of a key, with anything that is not a name taken out of it.
// A kind and a scope arrive from callers, and a key is a path in every gateway that maps a bucket
// onto a filesystem: `../` in a name is not a name, and an empty component is not a directory.
func cleanPath(value string) []string {
	out := make([]string, 0, 3)
	for _, part := range strings.Split(strings.TrimSpace(value), "/") {
		cleaned := strings.Builder{}
		for _, r := range part {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
				r == '-', r == '_', r == '.':
				cleaned.WriteRune(r)
			}
		}
		if one := strings.Trim(cleaned.String(), "."); one != "" {
			out = append(out, one)
		}
	}
	return out
}

type s3Bucket struct {
	client *s3.Client
	bucket string
	prefix string
}

// NewS3Bucket reaches a bucket. The credentials are left to the SDK's own chain unless a key pair is
// configured — a deployment on AWS has a role, and asking it to keep a secret for one bucket is work
// with nothing to show for it.
func NewS3Bucket(ctx context.Context, config S3Config) (Bucket, error) {
	region := config.region()
	var (
		settings aws.Config
		err      error
	)
	if config.AccessKey != "" {
		settings = aws.Config{
			Region:      region,
			Credentials: credentials.NewStaticCredentialsProvider(config.AccessKey, config.SecretKey, ""),
		}
	} else {
		// No region is passed when none was configured: on AWS the chain already knows it — the
		// environment, the profile, or the instance itself — and a deployment that has to name its
		// own region in this file is a deployment that will one day name the wrong one.
		options := make([]func(*awsconfig.LoadOptions) error, 0, 1)
		if region != "" {
			options = append(options, awsconfig.WithRegion(region))
		}
		settings, err = awsconfig.LoadDefaultConfig(ctx, options...)
		if err != nil {
			return nil, fmt.Errorf("read the s3 credentials: %w", err)
		}
	}
	client := s3.NewFromConfig(settings, func(options *s3.Options) {
		if endpoint := strings.TrimSpace(config.Endpoint); endpoint != "" {
			// A gateway is addressed path-style — `http://host:9000/bucket/key` — because it has no
			// DNS of its own to put a bucket in front of.
			options.BaseEndpoint = aws.String(endpoint)
			options.UsePathStyle = true
		}
	})
	if strings.TrimSpace(config.Bucket) == "" {
		return nil, fmt.Errorf("an s3 object store needs a bucket")
	}
	return &s3Bucket{client: client, bucket: config.Bucket, prefix: config.Prefix}, nil
}

func (b *s3Bucket) Key(scope, kind, id string) string {
	return S3Config{Prefix: b.prefix}.Key(scope, kind, id)
}

// region is the one the client signs for. A deployment on AWS answers it already; a gateway has no
// opinion about regions and still has to be given one to sign with, so it gets the neutral default.
func (c S3Config) region() string {
	if region := strings.TrimSpace(c.Region); region != "" {
		return region
	}
	if strings.TrimSpace(c.Endpoint) != "" {
		return "us-east-1"
	}
	return ""
}

// Ensure creates the bucket if it is not there. A bucket that exists is left alone — including one
// somebody else created, which is the answer a deployment sharing a bucket wants — and the answer is
// whether it can be written to at all, so a missing bucket still fails at boot rather than on the
// first upload.
func (b *s3Bucket) Ensure(ctx context.Context) error {
	_, read := b.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(b.bucket)})
	if read == nil {
		return nil
	}
	_, created := b.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(b.bucket)})
	// The error a second process racing this one gets is the bucket being there, which is the outcome
	// both wanted; anything else shows up in the check below.
	_, again := b.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(b.bucket)})
	if again == nil {
		return nil
	}
	// Both answers, because they are different faults: no credentials, no permission, and a bucket
	// that is really not there all read the same from "it is not there".
	return fmt.Errorf("bucket %q could not be read or created: %w", b.bucket, errors.Join(read, created, again))
}

func (b *s3Bucket) Put(ctx context.Context, key string, body []byte, contentType string) error {
	if _, err := b.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(b.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(contentType),
	}); err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

func (b *s3Bucket) Get(ctx context.Context, key string) ([]byte, error) {
	stored, err := b.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", key, err)
	}
	defer stored.Body.Close()
	body, err := io.ReadAll(stored.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", key, err)
	}
	return body, nil
}

// Delete takes the keys one call at a time rather than in one batch: the callers here delete a row's
// worth of bytes, and a batch API that takes a hundred is not worth the shape it imposes on them.
func (b *s3Bucket) Delete(ctx context.Context, keys []string) error {
	var first error
	for _, key := range keys {
		if _, err := b.client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(b.bucket),
			Key:    aws.String(key),
		}); err != nil && first == nil {
			first = fmt.Errorf("delete %s: %w", key, err)
		}
	}
	return first
}
