package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// A Record says which versions the schema of one build serves: every backend
// whose commit's time is at or after the boundary's. Times are committer
// times, in seconds since 1970.
type Record struct {
	// Tag is the tag of the build's images.
	Tag        string
	CommitTime int64
	// BoundaryName is a version, all when the boundary is 0, or none when
	// the build serves no version but its own.
	BoundaryTime int64
	BoundaryName string
	// Reason says why no older version is served, in a word of
	// scripts/schema-record.
	Reason string
	// TagsAsHeld says that the versions compared were those the checkout
	// held, which may have lacked some.
	TagsAsHeld bool
}

// ParseRecord reads a record from the texts a build carries: its tag, its
// commit's time, the line scripts/schema-record prints, and yes or no.
func ParseRecord(tag, commitTime, servesFrom, tagsAsHeld string) (Record, error) {
	fail := func(what string) (Record, error) {
		return Record{}, fmt.Errorf("the build's schema record is faulty: %s", what)
	}
	r := Record{Tag: tag}
	if tag == "" {
		return fail("it has no tag")
	}
	var err error
	if r.CommitTime, err = strconv.ParseInt(commitTime, 10, 64); err != nil {
		return fail(fmt.Sprintf("the commit's time is %q", commitTime))
	}
	fields := strings.Fields(servesFrom)
	if len(fields) != 3 {
		return fail(fmt.Sprintf("the versions served are %q", servesFrom))
	}
	if r.BoundaryTime, err = strconv.ParseInt(fields[0], 10, 64); err != nil {
		return fail(fmt.Sprintf("the boundary's time is %q", fields[0]))
	}
	r.BoundaryName, r.Reason = fields[1], fields[2]
	switch tagsAsHeld {
	case "yes":
		r.TagsAsHeld = true
	case "no":
	default:
		return fail(fmt.Sprintf("whether the tags were as held is %q", tagsAsHeld))
	}
	return r, nil
}

// WriteRecord stores a build's record as the database's, and reports whether
// it did: a record of a build whose commit is as new or newer is left. An
// older build's migration step changes nothing in a newer schema, so after a
// rollback the newer build's record still describes it.
func WriteRecord(ctx context.Context, db *sql.DB, r Record) (bool, error) {
	result, err := db.ExecContext(ctx, `
		INSERT INTO schema_record (tag, commit_time, boundary_time, boundary_name, reason, tags_as_held)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (only_row) DO UPDATE SET
			tag = EXCLUDED.tag, commit_time = EXCLUDED.commit_time,
			boundary_time = EXCLUDED.boundary_time, boundary_name = EXCLUDED.boundary_name,
			reason = EXCLUDED.reason, tags_as_held = EXCLUDED.tags_as_held,
			written_at = EXCLUDED.written_at
		WHERE schema_record.commit_time < EXCLUDED.commit_time`,
		r.Tag, r.CommitTime, r.BoundaryTime, r.BoundaryName, r.Reason, r.TagsAsHeld)
	// The first migration makes the table, and one that has run is not run
	// again after an edit.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == undefinedTable {
		return false, fmt.Errorf("writing the schema record: this database was made by an earlier first migration and must be started again as a new one: %w", err)
	}
	if err != nil {
		return false, fmt.Errorf("writing the schema record: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("writing the schema record: %w", err)
	}
	return n > 0, nil
}
