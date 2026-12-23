//go:build integration

package migrations_test

import (
	"database/sql"
	"fmt"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/storage/migrations"
	"github.com/robpatriot/nommie/internal/testdb"
)

// The SQLSTATEs of the constraints a row can break.
const (
	srCheckViolation   = "23514"
	srUniqueViolation  = "23505"
	srNotNullViolation = "23502"
)

func srRecordDB(t *testing.T) (*pgxpool.Pool, *sql.DB) {
	t.Helper()
	owner := testdb.Owner(t, testdb.New(t))
	db := stdlib.OpenDBFromPool(owner)
	t.Cleanup(func() { _ = db.Close() })
	return owner, db
}

// srStored reads the rows of the schema record.
func srStored(t interface {
	Helper()
	Fatalf(string, ...any)
}, db *sql.DB) []migrations.Record {
	t.Helper()
	rows, err := db.Query("SELECT tag, commit_time, boundary_time, boundary_name, reason, tags_as_held FROM schema_record")
	if err != nil {
		t.Fatalf("reading the schema record: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var stored []migrations.Record
	for rows.Next() {
		var r migrations.Record
		if err := rows.Scan(&r.Tag, &r.CommitTime, &r.BoundaryTime, &r.BoundaryName, &r.Reason, &r.TagsAsHeld); err != nil {
			t.Fatalf("reading the schema record: %v", err)
		}
		stored = append(stored, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading the schema record: %v", err)
	}
	return stored
}

func srWantStored(t *testing.T, db *sql.DB, want migrations.Record) {
	t.Helper()
	stored := srStored(t, db)
	if len(stored) != 1 || stored[0] != want {
		t.Errorf("stored %+v, want only %+v", stored, want)
	}
}

func srWrite(t *testing.T, db *sql.DB, r migrations.Record, want bool) {
	t.Helper()
	wrote, err := migrations.WriteRecord(t.Context(), db, r)
	if err != nil {
		t.Fatalf("WriteRecord(%+v): %v", r, err)
	}
	if wrote != want {
		t.Errorf("WriteRecord(%+v) = %v, want %v", r, wrote, want)
	}
}

var srBase = migrations.Record{
	Tag:          "0123456789abcdef0123456789abcdef01234567",
	CommitTime:   1_700_000_000,
	BoundaryTime: 1_690_000_000,
	BoundaryName: "v2027.1.1",
	Reason:       "removal",
}

var srNewer = migrations.Record{
	Tag:          "89abcdef0123456789abcdef0123456789abcdef-dirty-20270101T000000",
	CommitTime:   1_700_000_001,
	BoundaryTime: 0,
	BoundaryName: "all",
	Reason:       "history",
	TagsAsHeld:   true,
}

func srRecords() *rapid.Generator[migrations.Record] {
	return rapid.Custom(func(t *rapid.T) migrations.Record {
		commit := rapid.Int64Range(0, 1<<40).Draw(t, "commit time")
		return migrations.Record{
			Tag:          rapid.StringMatching(`[0-9a-f]{40}(-dirty-[0-9]{8}T[0-9]{6})?`).Draw(t, "tag"),
			CommitTime:   commit,
			BoundaryTime: rapid.Int64Range(0, commit).Draw(t, "boundary time"),
			BoundaryName: rapid.SampledFrom([]string{"all", "none", "v2027.1.1", "v2027.12.30-rc.4"}).Draw(t, "boundary name"),
			Reason:       rapid.SampledFrom([]string{"first-migration", "removal", "limit", "history"}).Draw(t, "reason"),
			TagsAsHeld:   rapid.Bool().Draw(t, "tags as held"),
		}
	})
}

func srYesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// What a build carries as texts is read back as the record it describes.
func TestParseRecordReadsABuildsTexts(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		want := srRecords().Draw(t, "record")
		commit := strconv.FormatInt(want.CommitTime, 10)
		serves := fmt.Sprintf("%d %s %s", want.BoundaryTime, want.BoundaryName, want.Reason)
		got, err := migrations.ParseRecord(want.Tag, commit, serves, srYesNo(want.TagsAsHeld))
		if err != nil {
			t.Fatalf("ParseRecord: %v", err)
		}
		if got != want {
			t.Fatalf("ParseRecord = %+v, want %+v", got, want)
		}
	})
}

func TestParseRecordRefusesFaultyTexts(t *testing.T) {
	t.Parallel()
	const tag, commit, serves, held = "abc", "1700000000", "0 all history", "no"
	for name, texts := range map[string][4]string{
		"no tag":                      {"", commit, serves, held},
		"no commit time":              {tag, "", serves, held},
		"commit time not a number":    {tag, "yesterday", serves, held},
		"no versions served":          {tag, commit, "", held},
		"versions served short":       {tag, commit, "0 all", held},
		"versions served long":        {tag, commit, "0 all history extra", held},
		"boundary time not a number":  {tag, commit, "then all history", held},
		"tags as held empty":          {tag, commit, serves, ""},
		"tags as held another word":   {tag, commit, serves, "true"},
		"commit time with a fraction": {tag, "1700000000.5", serves, held},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if r, err := migrations.ParseRecord(texts[0], texts[1], texts[2], texts[3]); err == nil {
				t.Errorf("ParseRecord%q = %+v, want an error", texts, r)
			}
		})
	}
}

// Criterion 10: none stored, then older, equal and newer builds. Every field is
// kept, and a replaced record says when it was written.
func TestWriteRecordMovesOnlyForward(t *testing.T) {
	t.Parallel()
	owner, db := srRecordDB(t)
	if stored := srStored(t, db); len(stored) != 0 {
		t.Fatalf("a freshly migrated database holds %+v, want no schema record", stored)
	}
	srWrite(t, db, srBase, true)
	srWantStored(t, db, srBase)

	older := srNewer
	older.CommitTime = srBase.CommitTime - 1
	srWrite(t, db, older, false)
	srWantStored(t, db, srBase)

	equal := srNewer
	equal.CommitTime = srBase.CommitTime
	srWrite(t, db, equal, false)
	srWantStored(t, db, srBase)

	exec(t, owner, "UPDATE schema_record SET written_at = '2001-01-01T00:00:00Z'")
	srWrite(t, db, srNewer, true)
	srWantStored(t, db, srNewer)
	var moved bool
	if err := owner.QueryRow(t.Context(), "SELECT written_at > '2001-01-02T00:00:00Z' FROM schema_record").Scan(&moved); err != nil {
		t.Fatal(err)
	}
	if !moved {
		t.Error("written_at still holds the time of the record replaced")
	}

	// A rollback does not lower it.
	srWrite(t, db, srBase, false)
	srWantStored(t, db, srNewer)
}

// Whatever builds migrate a database, in whatever order, it holds the record of
// the first of the newest ones.
func TestWriteRecordKeepsTheNewestBuild(t *testing.T) {
	t.Parallel()
	_, db := srRecordDB(t)
	rapid.Check(t, func(rt *rapid.T) {
		if _, err := db.Exec("DELETE FROM schema_record"); err != nil {
			rt.Fatalf("clearing: %v", err)
		}
		// A few commit times, so that equal ones are drawn often.
		builds := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) migrations.Record {
			r := srRecords().Draw(rt, "record")
			r.CommitTime = rapid.Int64Range(100, 104).Draw(rt, "commit time")
			r.BoundaryTime = rapid.Int64Range(0, r.CommitTime).Draw(rt, "boundary time")
			return r
		}), 1, 6).Draw(rt, "builds")
		var want migrations.Record
		for i, b := range builds {
			newest := i == 0 || b.CommitTime > want.CommitTime
			if newest {
				want = b
			}
			wrote, err := migrations.WriteRecord(t.Context(), db, b)
			if err != nil {
				rt.Fatalf("WriteRecord(%+v): %v", b, err)
			}
			if wrote != newest {
				rt.Fatalf("write %d = %v, want %v", i, wrote, newest)
			}
		}
		stored := srStored(rt, db)
		if len(stored) != 1 || stored[0] != want {
			rt.Fatalf("stored %+v, want only %+v", stored, want)
		}
	})
}

// Criterion 10: a failure to write is reported, so that the job can fail.
func TestWriteRecordFailsWithoutTheTable(t *testing.T) {
	t.Parallel()
	owner, db := srRecordDB(t)
	exec(t, owner, "DROP TABLE schema_record")
	if wrote, err := migrations.WriteRecord(t.Context(), db, srBase); err == nil {
		t.Errorf("WriteRecord = %v, nil; want an error", wrote)
	}
}

func TestSchemaRecordTableRefusesImpossibleRows(t *testing.T) {
	t.Parallel()
	owner, db := srRecordDB(t)
	const insert = "INSERT INTO schema_record (only_row, tag, commit_time, boundary_time, boundary_name, reason, tags_as_held) VALUES "

	for _, tc := range []struct{ name, row, code string }{
		{"boundary after the commit", "(true, 'a', 100, 101, 'v2027.1.1', 'removal', false)", srCheckViolation},
		{"boundary before 1970", "(true, 'a', 100, -1, 'all', 'history', false)", srCheckViolation},
		{"unknown reason", "(true, 'a', 100, 0, 'all', 'other', false)", srCheckViolation},
		{"a row that is not the only one", "(false, 'a', 100, 0, 'all', 'history', false)", srCheckViolation},
		{"no tag", "(true, NULL, 100, 0, 'all', 'history', false)", srNotNullViolation},
		{"no boundary name", "(true, 'a', 100, 0, NULL, 'history', false)", srNotNullViolation},
	} {
		_, err := owner.Exec(t.Context(), insert+tc.row)
		assertCode(t, err, tc.code, tc.name)
	}

	// The boundary of a build that serves no earlier version is its own time.
	exec(t, owner, insert+"(true, 'a', 100, 100, 'none', 'removal', false)")
	_, err := owner.Exec(t.Context(), insert+"(true, 'b', 200, 0, 'all', 'history', false)")
	assertCode(t, err, srUniqueViolation, "a second row")

	// A record the table refuses is a failed write, which changes nothing.
	bad := srNewer
	bad.Reason = "other"
	if wrote, err := migrations.WriteRecord(t.Context(), db, bad); err == nil {
		t.Errorf("WriteRecord(%+v) = %v, nil; want an error", bad, wrote)
	}
	srWantStored(t, db, migrations.Record{Tag: "a", CommitTime: 100, BoundaryTime: 100, BoundaryName: "none", Reason: "removal"})
}

// Criterion 11: the restricted role reads the schema record and cannot change
// it, after the migration step has run once and again.
func TestRestrictedRoleOnlyReadsTheSchemaRecord(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	db := stdlib.OpenDBFromPool(owner)
	t.Cleanup(func() { _ = db.Close() })
	role, password := newRole(t), randomPassword()
	dropOwnedAtEnd(t, owner, role)
	for run := range 2 {
		if err := step(t.Context(), owner, role, password); err != nil {
			t.Fatalf("the migration step, run %d: %v", run, err)
		}
	}
	srWrite(t, db, srBase, true)

	conn := mustConnectAs(t, owner, role, password)
	var tag string
	if err := conn.QueryRow(t.Context(), "SELECT tag FROM schema_record").Scan(&tag); err != nil || tag != srBase.Tag {
		t.Errorf("reading: %q, %v; want %q", tag, err, srBase.Tag)
	}
	for what, statement := range map[string]string{
		"inserting":  "INSERT INTO schema_record (tag, commit_time, boundary_time, boundary_name, reason, tags_as_held) VALUES ('x', 1, 0, 'all', 'history', false)",
		"updating":   "UPDATE schema_record SET commit_time = 9000000000",
		"deleting":   "DELETE FROM schema_record",
		"truncating": "TRUNCATE schema_record",
		"dropping":   "DROP TABLE schema_record",
	} {
		_, err := conn.Exec(t.Context(), statement)
		assertCode(t, err, insufficientPrivilege, what)
	}
	srWantStored(t, db, srBase)
}

// Criterion 11, for nommie_app itself, as a test database gives it.
func TestNommieAppOnlyReadsTheSchemaRecord(t *testing.T) {
	t.Parallel()
	app := testdb.New(t)
	var rows int
	if err := app.QueryRow(t.Context(), "SELECT count(*) FROM schema_record").Scan(&rows); err != nil {
		t.Errorf("reading: %v", err)
	}
	for what, statement := range map[string]string{
		"inserting": "INSERT INTO schema_record (tag, commit_time, boundary_time, boundary_name, reason, tags_as_held) VALUES ('x', 1, 0, 'all', 'history', false)",
		"updating":  "UPDATE schema_record SET commit_time = 1",
		"deleting":  "DELETE FROM schema_record",
	} {
		_, err := app.Exec(t.Context(), statement)
		assertCode(t, err, insufficientPrivilege, what)
	}
}
