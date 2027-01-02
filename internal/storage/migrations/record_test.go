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
	srCheckViolation  = "23514"
	srUniqueViolation = "23505"
)

func srRecordDB(t *testing.T) (*pgxpool.Pool, *sql.DB) {
	t.Helper()
	owner := testdb.Owner(t, testdb.New(t))
	db := stdlib.OpenDBFromPool(owner)
	t.Cleanup(func() { _ = db.Close() })
	return owner, db
}

// srStored reads the rows of the schema record.
func srStored(t *testing.T, db *sql.DB) []migrations.Record {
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
		"no tag":                     {"", commit, serves, held},
		"commit time not a number":   {tag, "yesterday", serves, held},
		"versions served short":      {tag, commit, "0 all", held},
		"boundary time not a number": {tag, commit, "then all history", held},
		"tags as held another word":  {tag, commit, serves, "true"},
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
	srWrite(t, db, srBase, true)
	const insert = "INSERT INTO schema_record (only_row, tag, commit_time, boundary_time, boundary_name, reason, tags_as_held) VALUES "
	for _, tc := range []struct{ name, statement, code string }{
		{"a boundary after the commit", "UPDATE schema_record SET boundary_time = commit_time + 1", srCheckViolation},
		{"a second row", insert + "(true, 'b', 200, 0, 'all', 'history', false)", srUniqueViolation},
		{"a row that is not the only one", insert + "(false, 'b', 200, 0, 'all', 'history', false)", srCheckViolation},
	} {
		_, err := owner.Exec(t.Context(), tc.statement)
		assertCode(t, err, tc.code, tc.name)
	}

	// A record the table refuses is a failed write, which changes nothing.
	bad := srNewer
	bad.Reason = "other"
	if wrote, err := migrations.WriteRecord(t.Context(), db, bad); err == nil {
		t.Errorf("WriteRecord(%+v) = %v, nil; want an error", bad, wrote)
	}
	srWantStored(t, db, srBase)
}
