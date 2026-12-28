package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTurnPostgresUpgradedDatabase(t *testing.T) {
	dsn := os.Getenv("TURN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set TURN_TEST_DATABASE_URL to verify database upgrades")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || strings.TrimPrefix(parsed.Path, "/") != "facetivo_turn_hardening" {
		t.Fatal("Upgrade verification requires facetivo_turn_hardening")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root, err := Open(ctx, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("upgrade_test_%d", time.Now().UnixNano())
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	root.Close()
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	dsn = parsed.String()
	conn, err := Open(ctx, withSimpleProtocol(dsn), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `CREATE TABLE schema_migrations(version text PRIMARY KEY,applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	names, err := migrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "20261031110000" {
			break
		}
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES($1)`, name); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.ExecContext(ctx, `
 INSERT INTO users(id,username,name,role_key,status) VALUES('00000000-0000-0000-0000-000000000001','upgrade','test','owner','active');
 INSERT INTO providers(id,slug,name,base_url) VALUES('00000000-0000-0000-0000-000000000002','upgrade','test','http://127.0.0.1:1');
 INSERT INTO conversations(id,title,created_by,provider_id,model_id,next_message_seq) VALUES('00000000-0000-0000-0000-000000000003','test','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000002','mock',3);
 INSERT INTO messages(id,conversation_id,role,seq,content,status) VALUES
 ('00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000003','user',1,'old user','complete'),
 ('00000000-0000-0000-0000-000000000005','00000000-0000-0000-0000-000000000003','assistant',2,'','streaming'),
 ('00000000-0000-0000-0000-000000000006','00000000-0000-0000-0000-000000000003','tool_call',3,'','complete');
 INSERT INTO message_chunks(message_id,seq,content) VALUES('00000000-0000-0000-0000-000000000005',1,'old prefix');
 INSERT INTO messages(id,conversation_id,role,seq,content,status,prompt_tokens,completion_tokens,created_at)
 SELECT gen_random_uuid(),id,'assistant',4,'old reply','complete',250,30,now() FROM conversations;
 INSERT INTO messages(id,conversation_id,role,seq,content,status,prompt_tokens,created_at)
 SELECT gen_random_uuid(),id,'assistant',5,'expired','complete',60,now()-interval '100 days' FROM conversations;
 UPDATE conversations SET next_message_seq=5;
 INSERT INTO tool_calls(id,conversation_id,name,arguments,status,result) VALUES('00000000-0000-0000-0000-000000000006','00000000-0000-0000-0000-000000000003','ask_user','{}','awaiting_input','{"question":"old?"}');`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, dsn); err != nil {
		t.Fatal("upgrade rerun failed", err)
	}
	var content, status, code string
	if err := conn.QueryRowContext(ctx, `SELECT content,status,error_code FROM messages WHERE seq=2`).Scan(&content, &status, &code); err != nil {
		t.Fatal(err)
	}
	if content != "old prefix" || status != "partial" || code != "" {
		t.Fatalf("legacy streaming output was lost or incorrectly marked complete: %q %q %q", content, status, code)
	}
	if err := conn.QueryRowContext(ctx, `SELECT status,error_code FROM tool_calls`).Scan(&status, &code); err != nil || status != "interrupted" || code != "" {
		t.Fatalf("legacy side effect was not interrupted: %q %q %v", status, code, err)
	}
	var interrupted string
	if err := conn.QueryRowContext(ctx, `SELECT content FROM messages WHERE role='tool_result'`).Scan(&interrupted); err != nil || interrupted != `{"error":"interrupted"}` {
		t.Fatalf("legacy tool result did not record the interruption: %q %v", interrupted, err)
	}
	var count int
	var automated bool
	if err := conn.QueryRowContext(ctx, `SELECT
		to_regprocedure('record_message_token_usage()') IS NOT NULL
		OR to_regclass('message_token_usage') IS NOT NULL
		OR EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid='messages'::regclass AND tgname='messages_usage')`).
		Scan(&automated); err != nil || automated {
		t.Fatalf("unexpected database-side usage writer: %t %v", automated, err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM model_token_usage`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected one retained usage record after upgrade, got %d: %v", count, err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT prompt_tokens+completion_tokens FROM model_token_usage
		WHERE actor_id='00000000-0000-0000-0000-000000000001'`).Scan(&count); err != nil || count != 280 {
		t.Fatalf("legacy response usage missing or attributed to the wrong account: %d %v", count, err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE role='tool_result'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("legacy tool result was not settled: %d %v", count, err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM conversation_turns`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("legacy side effect was automatically retried: %d %v", count, err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE conversations SET title='after upgrade'`); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM conversation_events`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("event trigger recursed or did not fire: %d %v", count, err)
	}
}
