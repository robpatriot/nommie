package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// AdminUser is a user as an admin sees them.
type AdminUser struct {
	ID          engine.PlayerID
	DisplayName string
	Admin       bool
	// Email is the verified email of the user's latest sign-in. It is
	// personal data: never log it.
	Email     string
	CreatedAt time.Time
}

// An AuditAction is the kind of change an audit entry records.
type AuditAction int

const (
	// AuditBootstrapAdmin: a sign-in made the first admin.
	AuditBootstrapAdmin AuditAction = iota + 1
	AuditGrantAdmin
	AuditRevokeAdmin
	// AuditDeleteGame: an admin deleted a game only an admin could delete.
	AuditDeleteGame
)

// AuditGame is what the audit log keeps of a deleted game.
type AuditGame struct {
	ID    GameID
	Name  string
	Phase engine.Phase
}

// AuditEntry is a change to record in the audit log. Actor is zero for the
// bootstrap admin and Target zero for a deleted game; Game is set only for
// a deleted game. The table refuses any other shape.
type AuditEntry struct {
	At     time.Time
	Action AuditAction
	Actor  engine.PlayerID
	Target engine.PlayerID
	Game   *AuditGame
}

// AuditUser is the actor or the target of an audit entry, as they are now.
type AuditUser struct {
	ID          engine.PlayerID
	DisplayName string
	Admin       bool
}

// AuditRecord is an entry of the audit log as it is read. Actor, Target and
// Game are nil where the action has none.
type AuditRecord struct {
	ID     int64
	At     time.Time
	Action AuditAction
	Actor  *AuditUser
	Target *AuditUser
	Game   *AuditGame
}

// UserIsAdmin reports whether the user is an admin, or returns ErrNoUser.
func UserIsAdmin(ctx context.Context, tx pgx.Tx, id engine.PlayerID) (bool, error) {
	admin, err := db.New(tx).UserIsAdmin(ctx, int64(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("reading whether user %d is an admin: %w", id, ErrNoUser)
	}
	if err != nil {
		return false, fmt.Errorf("reading whether user %d is an admin: %w", id, err)
	}
	return admin, nil
}

// AdminUserByID returns the user as an admin sees them, or ErrNoUser.
func AdminUserByID(ctx context.Context, conn Conn, id engine.PlayerID) (AdminUser, error) {
	row, err := db.New(conn).AdminUserByID(ctx, int64(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminUser{}, fmt.Errorf("reading user %d: %w", id, ErrNoUser)
	}
	if err != nil {
		return AdminUser{}, fmt.Errorf("reading user %d: %w", id, err)
	}
	return adminUserRow(row).toAdminUser(), nil
}

// SearchUsers returns up to limit of the users whose display name or email
// holds the query, without regard to case, newest account first: by id,
// descending. An empty query matches everyone. With after, the list
// continues below that id; with zero, it starts from the newest.
func SearchUsers(ctx context.Context, conn Conn, query string, after engine.PlayerID, limit int) ([]AdminUser, error) {
	rows, err := db.New(conn).SearchUsers(ctx, db.SearchUsersParams{
		Query:    query,
		AfterID:  playerColumn(after),
		PageSize: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("searching the users: %w", err)
	}
	users := make([]AdminUser, len(rows))
	for i, row := range rows {
		users[i] = adminUserRow(row).toAdminUser()
	}
	return users, nil
}

// adminUserRow is the columns both reads of a user as an admin sees them
// return.
type adminUserRow db.AdminUserByIDRow

func (row adminUserRow) toAdminUser() AdminUser {
	return AdminUser{
		ID:          engine.PlayerID(row.ID),
		DisplayName: row.DisplayName,
		Admin:       row.IsAdmin,
		Email:       row.Email,
		CreatedAt:   row.CreatedAt.Time,
	}
}

// InsertAudit records an entry in the audit log, in the transaction of the
// change it records.
func InsertAudit(ctx context.Context, tx pgx.Tx, entry AuditEntry) error {
	action, err := auditActionColumn(entry.Action)
	if err != nil {
		return fmt.Errorf("recording an audit entry: %w", err)
	}
	params := db.InsertAdminAuditParams{
		At:           timestamp(entry.At),
		Action:       action,
		ActorID:      playerColumn(entry.Actor),
		TargetUserID: playerColumn(entry.Target),
	}
	if game := entry.Game; game != nil {
		phase, err := phaseColumn(game.Phase)
		if err != nil {
			return fmt.Errorf("recording an audit entry: %w", err)
		}
		params.GameID = pgtype.Int8{Int64: int64(game.ID), Valid: true}
		params.GameName = pgtype.Text{String: game.Name, Valid: true}
		params.GamePhase = db.NullGamePhase{GamePhase: phase, Valid: true}
	}
	if err := db.New(tx).InsertAdminAudit(ctx, params); err != nil {
		return fmt.Errorf("recording an audit entry: %w", err)
	}
	return nil
}

// AuditLog returns up to limit entries of the audit log, newest first: by
// id, descending. With after, the list continues below that id; with zero,
// it starts from the newest.
func AuditLog(ctx context.Context, conn Conn, after int64, limit int) ([]AuditRecord, error) {
	rows, err := db.New(conn).ListAdminAudit(ctx, db.ListAdminAuditParams{
		AfterID:  pgtype.Int8{Int64: after, Valid: after != 0},
		PageSize: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("reading the audit log: %w", err)
	}
	records := make([]AuditRecord, len(rows))
	for i, row := range rows {
		action, err := auditActionOf(row.Action)
		if err != nil {
			return nil, fmt.Errorf("reading audit entry %d: %w", row.ID, err)
		}
		record := AuditRecord{ID: row.ID, At: row.At.Time, Action: action}
		if row.ActorID.Valid {
			record.Actor = &AuditUser{
				ID:          engine.PlayerID(row.ActorID.Int64),
				DisplayName: row.ActorDisplayName.String,
				Admin:       row.ActorIsAdmin.Bool,
			}
		}
		if row.TargetUserID.Valid {
			record.Target = &AuditUser{
				ID:          engine.PlayerID(row.TargetUserID.Int64),
				DisplayName: row.TargetDisplayName.String,
				Admin:       row.TargetIsAdmin.Bool,
			}
		}
		if row.GameID.Valid {
			phase, err := phaseOf(row.GamePhase.GamePhase)
			if err != nil {
				return nil, fmt.Errorf("reading audit entry %d: %w", row.ID, err)
			}
			record.Game = &AuditGame{ID: GameID(row.GameID.Int64), Name: row.GameName.String, Phase: phase}
		}
		records[i] = record
	}
	return records, nil
}

func auditActionColumn(action AuditAction) (db.AdminAction, error) {
	switch action {
	case AuditBootstrapAdmin:
		return db.AdminActionBootstrapAdmin, nil
	case AuditGrantAdmin:
		return db.AdminActionGrantAdmin, nil
	case AuditRevokeAdmin:
		return db.AdminActionRevokeAdmin, nil
	case AuditDeleteGame:
		return db.AdminActionDeleteGame, nil
	}
	return "", fmt.Errorf("audit action %d is not an action", action)
}

func auditActionOf(column db.AdminAction) (AuditAction, error) {
	switch column {
	case db.AdminActionBootstrapAdmin:
		return AuditBootstrapAdmin, nil
	case db.AdminActionGrantAdmin:
		return AuditGrantAdmin, nil
	case db.AdminActionRevokeAdmin:
		return AuditRevokeAdmin, nil
	case db.AdminActionDeleteGame:
		return AuditDeleteGame, nil
	}
	return 0, fmt.Errorf("audit action %q is not an action", column)
}

// A DeployStarter is who started a deploy.
type DeployStarter int

const (
	// DeployManual: a person.
	DeployManual DeployStarter = iota + 1
	// DeployAutomatic: the poller.
	DeployAutomatic
)

// DeployReport is what the environment's last deploy wrote as it ended
// (internal/deployer/environment).
type DeployReport struct {
	FinishedAt time.Time
	StartedBy  DeployStarter
	// ExitCode is 0 when the deploy succeeded.
	ExitCode int
	// Tag is the tag of the images it deployed.
	Tag string
	// Version is the version it was started as, none or unknown.
	Version string
	// Status is the output of the deployer's status as printed.
	Status string
	// Hold is nil unless the poller has held the environment since.
	Hold *DeployHold
}

// DeployHold is why the poller deploys nothing until a person resumes it
// (internal/deployer/poller): Version needs what Reason says is missing.
type DeployHold struct {
	HeldAt  time.Time
	Version string
	Reason  string
}

// LastDeployReport returns the last deploy's report, and false when no
// deploy has written one.
func LastDeployReport(ctx context.Context, conn Conn) (DeployReport, bool, error) {
	row, err := db.New(conn).LastDeployReport(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeployReport{}, false, nil
	}
	if err != nil {
		return DeployReport{}, false, fmt.Errorf("reading the last deploy's report: %w", err)
	}
	var starter DeployStarter
	switch row.StartedBy {
	case db.DeployStarterManual:
		starter = DeployManual
	case db.DeployStarterAutomatic:
		starter = DeployAutomatic
	default:
		return DeployReport{}, false, fmt.Errorf("reading the last deploy's report: starter %q is not a starter", row.StartedBy)
	}
	var hold *DeployHold
	if row.HeldAt.Valid {
		hold = &DeployHold{HeldAt: row.HeldAt.Time, Version: row.HeldVersion.String, Reason: row.HeldReason.String}
	}
	return DeployReport{
		FinishedAt: row.FinishedAt.Time,
		StartedBy:  starter,
		ExitCode:   int(row.ExitCode),
		Tag:        row.Tag,
		Version:    row.Version,
		Status:     row.Status,
		Hold:       hold,
	}, true, nil
}
