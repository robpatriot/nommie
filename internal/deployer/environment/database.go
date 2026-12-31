package environment

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/schema"
)

// All are asked through psql in Postgres's own container, as the schema's
// owner, nommie, which every database has: the image lets a connection from
// inside the container sign in as any role with no password.

const readSchemaRecord = `SELECT to_regclass('public.schema_record') IS NOT NULL AS found \gset
\if :found
SELECT tag, commit_time, boundary_time, boundary_name, reason,
       CASE WHEN tags_as_held THEN 'yes' ELSE 'no' END
FROM schema_record;
\endif
`

// SchemaRecord reads the schema record of the environment's database. There
// is none in a database made before the table, or not yet migrated. Each of
// its two questions is given up after limit.
func (e *Environment) SchemaRecord(ctx context.Context, limit time.Duration) (record schema.Record, found bool, err error) {
	id, err := e.postgresWithin(ctx, limit)
	if err != nil {
		return schema.Record{}, false, err
	}
	ctx, cancel := withLimit(ctx, limit)
	defer cancel()
	out, err := e.psql(ctx, id, readSchemaRecord, "-F", " ")
	if err != nil {
		return schema.Record{}, false, err
	}
	line := strings.TrimSpace(out)
	if line == "" {
		return schema.Record{}, false, nil
	}
	record, ok := schema.ParseRecord(line)
	if !ok {
		return schema.Record{}, false, fmt.Errorf("the schema record is not one this version reads: %s", oneLine(line))
	}
	return record, true, nil
}

func (e *Environment) postgresWithin(ctx context.Context, limit time.Duration) (id string, err error) {
	ctx, cancel := withLimit(ctx, limit)
	defer cancel()
	return e.postgres(ctx)
}

// holdLimit is how long a hold's write is given in all.
const holdLimit = 10 * time.Second

// StoreHold writes a hold for the admin page, and ClearHold removes it, in the
// one row of deploy_report. The labels are what holds an environment: these
// are a copy. Each fails when no deploy has written the row.
func (e *Environment) StoreHold(ctx context.Context, version, reason string) error {
	return e.writeHold(ctx,
		"UPDATE deploy_report SET held_at = now(), held_version = :'held_version', held_reason = :'held_reason' RETURNING 1;\n",
		"-v", "held_version="+version, "-v", "held_reason="+reason)
}

// ClearHold removes the hold from the admin page.
func (e *Environment) ClearHold(ctx context.Context) error {
	return e.writeHold(ctx,
		"UPDATE deploy_report SET held_at = NULL, held_version = NULL, held_reason = NULL RETURNING 1;\n")
}

func (e *Environment) writeHold(ctx context.Context, sql string, args ...string) error {
	begun := time.Now()
	id, err := e.postgresWithin(ctx, holdLimit)
	if err != nil {
		return err
	}
	// A change: only the time ends it.
	ctx, cancel := withLimit(context.WithoutCancel(ctx), holdLimit-time.Since(begun))
	defer cancel()
	out, err := e.psql(ctx, id, sql, args...)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "" {
		return errors.New("no deploy has written a report")
	}
	return nil
}

// Report is how a deploy ended.
type Report struct {
	StartedBy    string
	ExitCode     int
	Tag, Version string
	// Status is what the deployer's status printed as the deploy ended.
	Status string
}

const storeReport = `INSERT INTO deploy_report (started_by, exit_code, tag, version, status)
VALUES (:'started_by', :'exit_code'::integer, :'tag', :'version',
  convert_from(decode(:'status_base64', 'base64'), 'UTF8'))
ON CONFLICT (only_row) DO UPDATE SET
  finished_at = EXCLUDED.finished_at, started_by = EXCLUDED.started_by,
  exit_code = EXCLUDED.exit_code, tag = EXCLUDED.tag,
  version = EXCLUDED.version, status = EXCLUDED.status,
  held_at = NULL, held_version = NULL, held_reason = NULL;
`

// StoreReport puts the report in the one row of deploy_report, which the admin
// page shows, and takes a hold off it. Each of its two steps is given up after
// limit.
func (e *Environment) StoreReport(ctx context.Context, report Report, limit time.Duration) error {
	id, err := e.postgresWithin(ctx, limit)
	if err != nil {
		return err
	}
	ctx, cancel := withLimit(ctx, limit)
	defer cancel()
	// What status printed holds emails, so it is kept off every command line:
	// it is set on standard input, ahead of the statement, in base64, whose
	// characters mean nothing to psql.
	sql := `\set status_base64 '` + base64.StdEncoding.EncodeToString([]byte(report.Status)) + "'\n" + storeReport
	_, err = e.psql(ctx, id, sql,
		"-v", "started_by="+report.StartedBy, "-v", fmt.Sprintf("exit_code=%d", report.ExitCode),
		"-v", "tag="+report.Tag, "-v", "version="+report.Version)
	return err
}

// psql runs sql in Postgres's container, and gives the rows alone. psql reads
// each value given with -v as :'name', so nothing in one is read as SQL.
func (e *Environment) psql(ctx context.Context, container, sql string, args ...string) (string, error) {
	command := append([]string{"psql", "-X", "-q", "-A", "-t", "-v", "ON_ERROR_STOP=1", "-U", "nommie", "-d", "nommie"}, args...)
	out, err := e.docker.Exec(ctx, container, sql, command...)
	var failed *docker.Error
	if errors.As(err, &failed) {
		return "", fmt.Errorf("psql ended with exit code %d: %s", failed.Code, oneLine(failed.Message+" "+out))
	}
	return out, err
}

func withLimit(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("no answer within %s", limit.Round(time.Second)))
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// ImageLabels reads the labels of an image on the host.
func (e *Environment) ImageLabels(ctx context.Context, image string) (map[string]string, error) {
	return e.docker.ImageLabels(ctx, image)
}

// BuildRecord reads the schema record that a backend's or a deployer's image
// carries in its labels, under the tag given. It reports false when they hold
// none that is whole.
func BuildRecord(labels map[string]string, tag string) (schema.Record, bool) {
	return schema.ParseRecord(strings.Join([]string{
		tag, labels[CommitTime], labels["nommie.serves-from"], labels["nommie.tags-as-held"],
	}, " "))
}
