//go:build integration

package migrations_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/storage/migrations"
)

// pencilVerifier is the SCRAM verifier of the password "pencil".
const pencilVerifier = "SCRAM-SHA-256$4096:W22ZaJ0SNY7soEsUEjb6gQ==$WG5d8oPm3OtcPnkdi4Uo7BkeZkBFzpcXkuLmtbsT4qY=:wfPLwcE6nTWhTAmQ7tl2KeoiWGPlZqQxSrmfPwDl2dU="

// printableASCII returns every character from U+0020 to U+007E, in order.
func printableASCII() []rune {
	var all []rune
	for r := ' '; r <= '~'; r++ {
		all = append(all, r)
	}
	return all
}

// grant runs the second half of the step, against a database whose schema is
// already applied.
func grant(ctx context.Context, owner *pgxpool.Pool, role, password string) error {
	db := stdlib.OpenDBFromPool(owner)
	defer func() { _ = db.Close() }()
	return migrations.GrantRole(ctx, db, role, password)
}

func mustStep(t *testing.T, owner *pgxpool.Pool, role, password string) {
	t.Helper()
	if err := step(t.Context(), owner, role, password); err != nil {
		t.Fatalf("the migration step: %v", err)
	}
}

// steppedDatabase returns a database of the test's own on which the step has
// run for a role of the test's own.
func steppedDatabase(t *testing.T) (owner *pgxpool.Pool, role, password string) {
	t.Helper()
	owner = newDatabase(t)
	role, password = newRole(t), randomPassword()
	dropOwnedAtEnd(t, owner, role)
	mustStep(t, owner, role, password)
	return owner, role, password
}

func mustExec(t *testing.T, owner *pgxpool.Pool, statement string) {
	t.Helper()
	if _, err := owner.Exec(t.Context(), statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

// queryText returns the single text the owner's query answers.
func queryText(t *testing.T, owner *pgxpool.Pool, query string, args ...any) string {
	t.Helper()
	var s string
	if err := owner.QueryRow(t.Context(), query, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s
}

func assertRefused(t *testing.T, conn *pgx.Conn, statement string) {
	t.Helper()
	_, err := conn.Exec(t.Context(), statement)
	assertCode(t, err, insufficientPrivilege, statement)
}

// signInRefused reports on rt unless the password is refused as a wrong one.
func signInRefused(t *testing.T, rt interface {
	Errorf(string, ...any)
}, owner *pgxpool.Pool, role, password string) {
	t.Helper()
	conn, err := connectAs(t.Context(), t, owner, role, password)
	if err == nil {
		_ = conn.Close(context.Background())
		rt.Errorf("the password %q signs in, want it refused", password)
		return
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != invalidPassword {
		rt.Errorf("signing in with %q: %v, want SQLSTATE %s", password, err, invalidPassword)
	}
}

func TestStepLetsTheRoleOnlyAddToAndReadTheAuditLog(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	conn := mustConnectAs(t, owner, role, password)
	ctx := t.Context()

	var user int64
	if err := conn.QueryRow(ctx,
		"INSERT INTO users (subject, email, display_name) VALUES ('s', 'a@example.test', 'Ann') RETURNING id").Scan(&user); err != nil {
		t.Fatalf("inserting a user: %v", err)
	}
	if _, err := conn.Exec(ctx,
		"INSERT INTO admin_audit (at, action, target_user_id) VALUES (now(), 'bootstrap_admin', $1)", user); err != nil {
		t.Fatalf("inserting into the audit log: %v", err)
	}
	var target int64
	if err := conn.QueryRow(ctx, "SELECT target_user_id FROM admin_audit").Scan(&target); err != nil || target != user {
		t.Fatalf("reading the audit log: %d, %v, want %d", target, err, user)
	}

	assertRefused(t, conn, "UPDATE admin_audit SET at = now()")
	assertRefused(t, conn, "DELETE FROM admin_audit")
	assertRefused(t, conn, "TRUNCATE admin_audit")
}

func TestStepLetsTheRoleOnlyReadTheDeployReportAndSchemaRecord(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	mustExec(t, owner, "INSERT INTO deploy_report (started_by, exit_code, tag, version, status) VALUES ('manual', 0, 'a-tag', 'v', 's')")
	mustExec(t, owner, "DELETE FROM schema_record")
	mustExec(t, owner, "INSERT INTO schema_record (tag, commit_time, boundary_time, boundary_name, reason, tags_as_held) VALUES ('a-tag', 1, 0, 'all', 'history', false)")
	conn := mustConnectAs(t, owner, role, password)

	for table, writes := range map[string][]string{
		"deploy_report": {
			"INSERT INTO deploy_report (started_by, exit_code, tag, version, status) VALUES ('manual', 0, 't', 'v', 's')",
			"UPDATE deploy_report SET tag = 'other'",
			"DELETE FROM deploy_report",
			"TRUNCATE deploy_report",
		},
		"schema_record": {
			"INSERT INTO schema_record (tag, commit_time, boundary_time, boundary_name, reason, tags_as_held) VALUES ('t', 1, 0, 'all', 'history', false)",
			"UPDATE schema_record SET tag = 'other'",
			"DELETE FROM schema_record",
			"TRUNCATE schema_record",
		},
	} {
		var tag string
		if err := conn.QueryRow(t.Context(), "SELECT tag FROM "+table).Scan(&tag); err != nil || tag != "a-tag" {
			t.Errorf("reading %s: %q, %v", table, tag, err)
		}
		for _, statement := range writes {
			assertRefused(t, conn, statement)
		}
	}
}

func TestStepGivesTheRoleRowRightsInEveryOtherTable(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	mustExec(t, owner, "CREATE TABLE added_since (id bigint GENERATED ALWAYS AS IDENTITY, x int)")
	mustStep(t, owner, role, password)
	conn := mustConnectAs(t, owner, role, password)

	rows, err := owner.Query(t.Context(), `SELECT tablename FROM pg_tables WHERE schemaname = 'public'
		AND tablename NOT IN ('admin_audit', 'deploy_report', 'goose_db_version', 'schema_record')`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(tables, "added_since") || !slices.Contains(tables, "users") {
		t.Fatalf("the tables found are %v", tables)
	}
	for _, table := range tables {
		column := queryText(t, owner,
			"SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position LIMIT 1", table)
		name := pgx.Identifier{table}.Sanitize()
		// Postgres checks the right even when a statement touches no row.
		for _, statement := range []string{
			"SELECT * FROM " + name + " WHERE false",
			"INSERT INTO " + name + " OVERRIDING SYSTEM VALUE SELECT * FROM " + name + " WHERE false",
			"UPDATE " + name + " SET " + pgx.Identifier{column}.Sanitize() + " = DEFAULT WHERE false",
			"DELETE FROM " + name + " WHERE false",
		} {
			if _, err := conn.Exec(t.Context(), statement); err != nil {
				t.Errorf("%s: %v", statement, err)
			}
		}
	}
}

func TestStepRemovesTableRightsGivenOutsideIt(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	mustExec(t, owner, "CREATE TABLE added_since (x int)")

	rights := []struct{ grant, held string }{
		{"TRUNCATE ON users", "has_table_privilege($1, 'users', 'TRUNCATE')"},
		{"SELECT ON users", "has_table_privilege($1, 'users', 'SELECT WITH GRANT OPTION')"},
		{"REFERENCES ON games", "has_table_privilege($1, 'games', 'REFERENCES')"},
		{"TRIGGER ON games", "has_table_privilege($1, 'games', 'TRIGGER')"},
		{"MAINTAIN ON plays", "has_table_privilege($1, 'plays', 'MAINTAIN')"},
		{"UPDATE (game_name) ON admin_audit", "has_column_privilege($1, 'admin_audit', 'game_name', 'UPDATE')"},
		{"DELETE ON admin_audit", "has_table_privilege($1, 'admin_audit', 'DELETE')"},
		{"INSERT (tag) ON deploy_report", "has_column_privilege($1, 'deploy_report', 'tag', 'INSERT')"},
		{"UPDATE (tag) ON schema_record", "has_column_privilege($1, 'schema_record', 'tag', 'UPDATE')"},
		{"DELETE ON goose_db_version", "has_table_privilege($1, 'goose_db_version', 'DELETE')"},
		{"TRUNCATE ON added_since", "has_table_privilege($1, 'added_since', 'TRUNCATE')"},
	}
	held := func(expression string) bool {
		var has bool
		if err := owner.QueryRow(t.Context(), "SELECT "+expression, role).Scan(&has); err != nil {
			t.Fatalf("%s: %v", expression, err)
		}
		return has
	}
	for _, r := range rights {
		statement := "GRANT " + r.grant + " TO " + pgx.Identifier{role}.Sanitize()
		if strings.Contains(r.held, "GRANT OPTION") {
			statement += " WITH GRANT OPTION"
		}
		mustExec(t, owner, statement)
		if !held(r.held) {
			t.Fatalf("%s did not give the right", statement)
		}
	}

	mustStep(t, owner, role, password)

	for _, r := range rights {
		if held(r.held) {
			t.Errorf("the right from GRANT %s remains", r.grant)
		}
	}
	conn := mustConnectAs(t, owner, role, password)
	assertRefused(t, conn, "TRUNCATE users")
	assertRefused(t, conn, "UPDATE admin_audit SET game_name = 'other'")
}

// largeObjectFunctions are the functions the role may not execute.
const largeObjectFunctions = "lo_creat(integer), lo_create(oid), lo_from_bytea(oid, bytea)"

// temporaryAndLargeObjects are the statements the role must be refused.
var temporaryAndLargeObjects = []string{
	"CREATE TEMPORARY TABLE refused_temporary (x int)",
	"SELECT lo_creat(-1)",
	"SELECT lo_create(0)",
	"SELECT lo_from_bytea(0, 'x'::bytea)",
}

// grantTemporaryAndLargeObjects gives the grantee, PUBLIC or a quoted role,
// the rights the step must remove.
func grantTemporaryAndLargeObjects(t *testing.T, owner *pgxpool.Pool, grantee string) {
	t.Helper()
	database := pgx.Identifier{owner.Config().ConnConfig.Database}.Sanitize()
	mustExec(t, owner, "GRANT TEMPORARY ON DATABASE "+database+" TO "+grantee)
	mustExec(t, owner, "GRANT EXECUTE ON FUNCTION "+largeObjectFunctions+" TO "+grantee)
}

// assertGrantedDirectly fails the test unless the grantee, "" for PUBLIC, is
// itself named as holding TEMPORARY and EXECUTE on each of the functions.
func assertGrantedDirectly(t *testing.T, owner *pgxpool.Pool, grantee string) {
	t.Helper()
	got := queryText(t, owner, `WITH g AS (
			SELECT CASE WHEN $1 = '' THEN 0::oid ELSE (SELECT oid FROM pg_roles WHERE rolname = $1) END AS oid)
		SELECT concat_ws(' ',
			(SELECT count(*) FROM pg_database d, aclexplode(d.datacl) a, g
				WHERE d.datname = current_database() AND a.grantee = g.oid AND a.privilege_type = 'TEMPORARY'),
			(SELECT count(*) FROM pg_proc p, aclexplode(p.proacl) a, g
				WHERE p.oid IN ('lo_creat(integer)'::regprocedure, 'lo_create(oid)'::regprocedure,
					'lo_from_bytea(oid, bytea)'::regprocedure)
				AND a.grantee = g.oid AND a.privilege_type = 'EXECUTE'))`, grantee)
	if got != "1 3" {
		t.Fatalf("grants to %q of TEMPORARY and EXECUTE: %s, want 1 3", grantee, got)
	}
}

// assertAllowed fails the test unless the role can do each of the things the
// step is to stop. Nothing it makes is kept.
func assertAllowed(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, statement := range temporaryAndLargeObjects {
		if _, err := tx.Exec(t.Context(), statement); err != nil {
			t.Fatalf("before the step, %s: %v", statement, err)
		}
	}
}

func TestStepStopsTheRoleMakingTemporaryTablesAndLargeObjects(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	conn := mustConnectAs(t, owner, role, password)
	for _, statement := range temporaryAndLargeObjects {
		assertRefused(t, conn, statement)
	}
}

func TestStepRemovesTemporaryAndLargeObjectRightsGivenOutsideIt(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	grantTemporaryAndLargeObjects(t, owner, "PUBLIC")
	grantTemporaryAndLargeObjects(t, owner, pgx.Identifier{role}.Sanitize())
	assertGrantedDirectly(t, owner, "")
	assertGrantedDirectly(t, owner, role)
	assertAllowed(t, mustConnectAs(t, owner, role, password))

	mustStep(t, owner, role, password)

	conn := mustConnectAs(t, owner, role, password)
	for _, statement := range temporaryAndLargeObjects {
		assertRefused(t, conn, statement)
	}
}

// The run that makes the role removes what PUBLIC holds.
func TestFirstStepRemovesTemporaryAndLargeObjectRightsOfPublic(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	role, password := newRole(t), randomPassword()
	dropOwnedAtEnd(t, owner, role)
	grantTemporaryAndLargeObjects(t, owner, "PUBLIC")
	assertGrantedDirectly(t, owner, "")

	mustStep(t, owner, role, password)

	conn := mustConnectAs(t, owner, role, password)
	for _, statement := range temporaryAndLargeObjects {
		assertRefused(t, conn, statement)
	}
}

func TestStepResetsTheRolesOwnSettings(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	conn := mustConnectAs(t, owner, role, password)
	show := func(c *pgx.Conn, setting string) string {
		var value string
		if err := c.QueryRow(t.Context(), "SHOW "+setting).Scan(&value); err != nil {
			t.Fatalf("SHOW %s: %v", setting, err)
		}
		return value
	}
	timeout := show(conn, "statement_timeout")
	readOnly := show(conn, "default_transaction_read_only")

	name := pgx.Identifier{role}.Sanitize()
	database := pgx.Identifier{owner.Config().ConnConfig.Database}.Sanitize()
	for _, statement := range []string{
		"ALTER ROLE " + name + " SET statement_timeout = '1ms'",
		"ALTER ROLE " + name + " IN DATABASE " + database + " SET default_transaction_read_only = on",
	} {
		if _, err := conn.Exec(t.Context(), statement); err != nil {
			t.Fatalf("%s as the role: %v", statement, err)
		}
	}

	mustStep(t, owner, role, password)

	after := mustConnectAs(t, owner, role, password)
	if got := show(after, "statement_timeout"); got != timeout {
		t.Errorf("statement_timeout = %q, want %q", got, timeout)
	}
	if got := show(after, "default_transaction_read_only"); got != readOnly {
		t.Errorf("default_transaction_read_only = %q, want %q", got, readOnly)
	}
	if _, err := after.Exec(t.Context(),
		"INSERT INTO users (subject, email, display_name) VALUES ('s', 'a@example.test', 'Ann')"); err != nil {
		t.Errorf("writing a row: %v", err)
	}
}

func TestStepReplacesAPasswordTheRoleSetItself(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	conn := mustConnectAs(t, owner, role, password)
	own := randomPassword()
	// The password is made of letters, digits and a hyphen.
	if _, err := conn.Exec(t.Context(), "ALTER ROLE "+pgx.Identifier{role}.Sanitize()+" PASSWORD '"+own+"'"); err != nil {
		t.Fatalf("changing the password as the role: %v", err)
	}
	mustConnectAs(t, owner, role, own)

	mustStep(t, owner, role, password)

	mustConnectAs(t, owner, role, password)
	signInRefused(t, t, owner, role, own)
}

// serverDatabases are the databases every server comes with that the role is to
// be kept out of.
var serverDatabases = []string{"postgres", "template1"}

// signInTo signs in to a database of the server and closes the connection at
// once: one left open on template1 stops other runs creating databases from it.
func signInTo(t *testing.T, u *url.URL, database string) error {
	t.Helper()
	at := *u
	at.Path = "/" + database
	conn, err := pgx.Connect(t.Context(), at.String())
	if err != nil {
		return err
	}
	return conn.Close(context.Background())
}

func roleURL(t *testing.T, role, password string) *url.URL {
	t.Helper()
	u := ownerURL(t)
	u.User = url.UserPassword(role, password)
	return u
}

// assertKeptOut fails the test unless the role is refused postgres and
// template1 for want of the right to connect, and can still sign in to the
// database that was migrated.
func assertKeptOut(t *testing.T, owner *pgxpool.Pool, role, password string) {
	t.Helper()
	for _, database := range serverDatabases {
		err := signInTo(t, roleURL(t, role, password), database)
		assertCode(t, err, insufficientPrivilege, "signing in to "+database)
	}
	if err := signInTo(t, roleURL(t, role, password), owner.Config().ConnConfig.Database); err != nil {
		t.Errorf("signing in to the migrated database: %v", err)
	}
}

// changeConnect runs a change to the rights on postgres and template1 under the
// lock the step takes, so that it cannot collide with a run of the step in
// another test.
func changeConnect(ctx context.Context, owner *pgxpool.Pool, statement string) error {
	return pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE pg_authid IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, statement)
		return err
	})
}

func TestStepKeepsTheRoleOutOfTheServersOwnDatabases(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	assertKeptOut(t, owner, role, password)
}

func TestStepRemovesTheRightToConnectGivenToTheRoleByName(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	databases := strings.Join(serverDatabases, ", ")
	name := pgx.Identifier{role}.Sanitize()
	// Runs before dropOwnedAtEnd's cleanup, so that a test that fails part way
	// leaves DROP OWNED no shared row to change outside the lock.
	t.Cleanup(func() {
		if err := changeConnect(context.Background(), owner, "REVOKE CONNECT ON DATABASE "+databases+" FROM "+name); err != nil {
			t.Errorf("revoking the test's grant: %v", err)
		}
	})
	if err := changeConnect(t.Context(), owner, "GRANT CONNECT ON DATABASE "+databases+" TO "+name); err != nil {
		t.Fatalf("granting CONNECT to the role: %v", err)
	}
	for _, database := range serverDatabases {
		if err := signInTo(t, roleURL(t, role, password), database); err != nil {
			t.Fatalf("before the step, signing in to %s: %v", database, err)
		}
	}

	mustStep(t, owner, role, password)

	assertKeptOut(t, owner, role, password)
}

func TestStepLeavesTheOwnerAbleToConnectToPostgres(t *testing.T) {
	t.Parallel()
	owner, _, _ := steppedDatabase(t)
	if super := queryText(t, owner, "SELECT rolsuper::text FROM pg_roles WHERE rolname = current_user"); super != "true" {
		t.Fatalf("the schema's owner is superuser = %s, want true", super)
	}
	if err := signInTo(t, ownerURL(t), "postgres"); err != nil {
		t.Errorf("the owner signing in to postgres: %v", err)
	}
}

// sentRecord is a pgx tracer that keeps the text of every statement sent, and
// of every parameter.
type sentRecord struct {
	mu   sync.Mutex
	sent []string
}

func (r *sentRecord) add(statement string, args []any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, statement)
	for _, arg := range args {
		if b, ok := arg.([]byte); ok {
			r.sent = append(r.sent, string(b))
			continue
		}
		r.sent = append(r.sent, fmt.Sprint(arg))
	}
}

func (r *sentRecord) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	sent := r.sent
	r.sent = nil
	return sent
}

func (r *sentRecord) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	r.add(data.SQL, data.Args)
	return ctx
}

func (r *sentRecord) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (r *sentRecord) TracePrepareStart(ctx context.Context, _ *pgx.Conn, data pgx.TracePrepareStartData) context.Context {
	r.add(data.SQL, nil)
	return ctx
}

func (r *sentRecord) TracePrepareEnd(context.Context, *pgx.Conn, pgx.TracePrepareEndData) {}

func (r *sentRecord) TraceBatchStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchStartData) context.Context {
	for _, q := range data.Batch.QueuedQueries {
		r.add(q.SQL, q.Arguments)
	}
	return ctx
}

func (r *sentRecord) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}

func (r *sentRecord) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

func TestStepSendsNoStatementOrParameterHoldingThePassword(t *testing.T) {
	t.Parallel()
	plain := newDatabase(t)
	role := newRole(t)
	dropOwnedAtEnd(t, plain, role)

	record := &sentRecord{}
	config := plain.Config()
	config.ConnConfig.Tracer = record
	traced, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)

	db := stdlib.OpenDBFromPool(traced)
	defer func() { _ = db.Close() }()
	if _, err := migrations.Apply(t.Context(), db); err != nil {
		t.Fatalf("applying the schema: %v", err)
	}

	// The first run makes the role and the second changes it.
	for _, run := range []string{"a missing role", "an existing role"} {
		// Letters and digits that no quoting changes, around characters that
		// quoting does change.
		head, tail := rand.Text(), rand.Text()
		password := head + `'q"u\o$%$$te` + tail
		record.take()
		if err := migrations.GrantRole(t.Context(), db, role, password); err != nil {
			t.Fatalf("%s: GrantRole: %v", run, err)
		}
		sent := record.take()
		if !slices.ContainsFunc(sent, func(s string) bool { return strings.Contains(s, role) }) {
			t.Fatalf("%s: nothing sent names the role, so the record is not of the step: %q", run, sent)
		}

		quotes := strings.ReplaceAll(password, `'`, `''`)
		forms := []string{
			password,
			head,
			tail,
			quotes,
			strings.ReplaceAll(quotes, `\`, `\\`),
			strings.ReplaceAll(password, `"`, `""`),
			strings.ReplaceAll(strings.ReplaceAll(password, `\`, `\\`), `'`, `\'`),
		}
		for _, s := range sent {
			for _, form := range forms {
				if strings.Contains(s, form) {
					t.Errorf("%s: what was sent holds the password as %q: %q", run, form, s)
					break
				}
			}
		}
		mustConnectAs(t, plain, role, password)
	}
}

func TestStepSetsAPasswordOfEveryPrintableCharacter(t *testing.T) {
	t.Parallel()
	password := string(printableASCII()) + " "
	owner := newDatabase(t)
	role := newRole(t)
	dropOwnedAtEnd(t, owner, role)
	mustStep(t, owner, role, password)

	mustConnectAs(t, owner, role, password)
	signInRefused(t, t, owner, role, strings.TrimSuffix(password, " "))
	signInRefused(t, t, owner, role, strings.TrimPrefix(password, " "))
	signInRefused(t, t, owner, role, strings.Replace(password, `\`, `\\`, 1))
	signInRefused(t, t, owner, role, strings.Replace(password, `'`, `''`, 1))
}

func TestStepTreatsAPasswordShapedLikeAVerifierAsAPassword(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	role := newRole(t)
	dropOwnedAtEnd(t, owner, role)
	mustStep(t, owner, role, pencilVerifier)

	mustConnectAs(t, owner, role, pencilVerifier)
	signInRefused(t, t, owner, role, "pencil")
}

func TestStepSignsInWithAnyPrintablePasswordAndNoOther(t *testing.T) {
	t.Parallel()
	owner, role, _ := steppedDatabase(t)
	rapid.Check(t, func(rt *rapid.T) {
		password := rapid.StringOfN(rapid.RuneFrom(printableASCII()), 1, 150, -1).Draw(rt, "password")
		if err := grant(t.Context(), owner, role, password); err != nil {
			rt.Fatalf("GrantRole with %q: %v", password, err)
		}
		conn, err := connectAs(t.Context(), t, owner, role, password)
		if err != nil {
			rt.Fatalf("signing in with %q: %v", password, err)
		}
		_ = conn.Close(context.Background())

		at := rapid.IntRange(0, len(password)-1).Draw(rt, "position")
		other := "a"
		if password[at] == 'a' {
			other = "b"
		}
		signInRefused(t, rt, owner, role, password[:at]+other+password[at+1:])
	})
}

// assertRefusal checks the error for a password that is not printable ASCII.
// hidden are parts of the password that the error must not hold.
func assertRefusal(t interface {
	Errorf(string, ...any)
}, err error, hidden ...string) {
	if err == nil {
		t.Errorf("GrantRole took the password, want it refused")
		return
	}
	if !strings.Contains(strings.ToLower(err.Error()), "ascii") {
		t.Errorf("error = %q, want it to say the password is not printable ASCII", err)
	}
	for _, part := range hidden {
		if strings.Contains(err.Error(), part) {
			t.Errorf("error = %q, which holds the password", err)
		}
	}
}

func TestStepRefusesAPasswordThatIsNotPrintableASCIIAndMakesNoRole(t *testing.T) {
	t.Parallel()
	owner, _, _ := steppedDatabase(t)
	role := newRole(t)
	dropOwnedAtEnd(t, owner, role)
	missing := func(t interface {
		Errorf(string, ...any)
	}) {
		var exists bool
		err := owner.QueryRow(context.Background(), "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", role).Scan(&exists)
		if err != nil || exists {
			t.Errorf("after a refused password, role exists = %v, %v, want it missing", exists, err)
		}
	}

	for name, bad := range map[string]string{
		"NUL": "\x00", "tab": "\t", "line feed": "\n", "unit separator": "\x1f", "DEL": "\x7f",
		"no-break space": "\u00a0", "a non-ASCII letter": "é", "a byte that is not UTF-8": "\xff",
	} {
		t.Run(name, func(t *testing.T) {
			head, tail := rand.Text(), rand.Text()
			assertRefusal(t, grant(t.Context(), owner, role, head+bad+tail), head, tail)
			missing(t)
		})
	}

	outside := rapid.OneOf(
		rapid.Int32Range(0, 0x1f),
		rapid.Just(int32(0x7f)),
		rapid.Int32Range(0x80, 0xd7ff),
		rapid.Int32Range(0xe000, 0x10ffff),
	)
	rapid.Check(t, func(rt *rapid.T) {
		printable := rapid.StringOfN(rapid.RuneFrom(printableASCII()), 0, 20, -1)
		head, tail := rand.Text(), rand.Text()
		password := head + printable.Draw(rt, "before") + string(outside.Draw(rt, "outside")) + printable.Draw(rt, "after") + tail
		assertRefusal(rt, grant(t.Context(), owner, role, password), head, tail)
		missing(rt)
	})
}

func TestStepRefusingAPasswordLeavesAnExistingRoleUnchanged(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	conn := mustConnectAs(t, owner, role, password)
	// A setting and a right that a run of the step would remove.
	if _, err := conn.Exec(t.Context(), "ALTER ROLE "+pgx.Identifier{role}.Sanitize()+" SET lock_timeout = '7s'"); err != nil {
		t.Fatalf("setting lock_timeout as the role: %v", err)
	}
	mustExec(t, owner, "GRANT TRUNCATE ON users TO "+pgx.Identifier{role}.Sanitize())

	state := func() string {
		return queryText(t, owner, `SELECT concat_ws(E'\n',
			(SELECT concat_ws(' ', rolpassword, rolcanlogin, rolsuper, rolcreatedb, rolcreaterole, rolreplication, rolbypassrls)
				FROM pg_authid WHERE oid = r.oid),
			(SELECT string_agg(concat_ws(' ', setdatabase, setconfig), ';' ORDER BY setdatabase)
				FROM pg_db_role_setting WHERE setrole = r.oid),
			(SELECT string_agg(concat_ws(' ', c.relname, a.privilege_type, a.is_grantable), ';' ORDER BY c.relname, a.privilege_type)
				FROM pg_class c, aclexplode(c.relacl) a WHERE a.grantee = r.oid),
			(SELECT string_agg(concat_ws(' ', t.attrelid, t.attnum, a.privilege_type), ';' ORDER BY t.attrelid, t.attnum, a.privilege_type)
				FROM pg_attribute t, aclexplode(t.attacl) a WHERE a.grantee = r.oid))
			FROM pg_authid r WHERE r.rolname = $1`, role)
	}
	before := state()

	for _, bad := range []string{"\t", "\x7f", "é"} {
		head, tail := rand.Text(), rand.Text()
		assertRefusal(t, grant(t.Context(), owner, role, head+bad+tail), head, tail)
		if after := state(); after != before {
			t.Errorf("after refusing a password with %q the role is\n%s\nwant\n%s", bad, after, before)
		}
	}
	mustConnectAs(t, owner, role, password)
}

func TestStepStoresADifferentSaltEachRun(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	salt := func() string {
		stored := queryText(t, owner, "SELECT rolpassword FROM pg_authid WHERE rolname = $1", role)
		rest, ok := strings.CutPrefix(stored, "SCRAM-SHA-256$4096:")
		salt, _, found := strings.Cut(rest, "$")
		if !ok || !found || salt == "" {
			t.Fatalf("the stored password is not a SCRAM-SHA-256 verifier of 4096 iterations")
		}
		return salt
	}
	first := salt()
	mustStep(t, owner, role, password)
	if second := salt(); second == first {
		t.Errorf("both runs stored the salt %q", first)
	}
}
