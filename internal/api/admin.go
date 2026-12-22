package api

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
)

// maxAdminPage is the most users or audit entries one call returns.
const maxAdminPage = 50

// adminService answers the calls an admin makes to run the site.
type adminService struct {
	admin    *admin.Service
	notifier Notifier
	log      *slog.Logger
}

// callerAdmin returns the caller, refusing one who is not an admin. The
// session's user was read from the database for this request, so a revoked
// admin is refused from their next call. A grant or a revoke checks again
// under the admins' lock; this check is what refuses the reads.
func callerAdmin(ctx context.Context) (engine.PlayerID, error) {
	user, err := auth.UserFrom(ctx)
	if err != nil {
		return 0, err
	}
	if !user.Admin {
		return 0, apierror.New(nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN)
	}
	return user.ID, nil
}

func (a adminService) SearchUsers(ctx context.Context, req *connect.Request[nommiev1.SearchUsersRequest]) (*connect.Response[nommiev1.SearchUsersResponse], error) {
	if _, err := callerAdmin(ctx); err != nil {
		return nil, err
	}
	size, after, err := adminPage(req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, err
	}
	// One user more than the page shows says whether another page follows.
	users, err := a.admin.Search(ctx, req.Msg.GetQuery(), engine.PlayerID(after), size+1)
	if err != nil {
		return nil, adminError(err, 0)
	}
	res := &nommiev1.SearchUsersResponse{}
	if len(users) > size {
		users = users[:size]
		res.NextPageToken = encodeIDToken(int64(users[size-1].ID))
	}
	res.Users = make([]*nommiev1.AdminUser, len(users))
	for i, user := range users {
		res.Users[i] = adminUserToWire(user)
	}
	return connect.NewResponse(res), nil
}

func (a adminService) GrantAdmin(ctx context.Context, req *connect.Request[nommiev1.GrantAdminRequest]) (*connect.Response[nommiev1.GrantAdminResponse], error) {
	user, err := a.set(ctx, req.Msg.GetUserId(), a.admin.Grant)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.GrantAdminResponse{User: user}), nil
}

func (a adminService) RevokeAdmin(ctx context.Context, req *connect.Request[nommiev1.RevokeAdminRequest]) (*connect.Response[nommiev1.RevokeAdminResponse], error) {
	user, err := a.set(ctx, req.Msg.GetUserId(), a.admin.Revoke)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.RevokeAdminResponse{User: user}), nil
}

// set makes the caller's grant or revoke of the target's admin role, and
// announces a change to the target's open streams.
func (a adminService) set(ctx context.Context, target int64, change func(context.Context, engine.PlayerID, engine.PlayerID, time.Time) (storage.AdminUser, bool, error)) (*nommiev1.AdminUser, error) {
	actor, err := callerAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if target < 1 {
		return nil, apierror.New(nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, FieldParam, "user_id")
	}
	user, changed, err := change(ctx, actor, engine.PlayerID(target), time.Now())
	if err != nil {
		return nil, adminError(err, target)
	}
	if changed {
		// The flag is part of the account, which the target's streams send.
		// It alters none of the lobby's lists.
		announceUser(ctx, a.notifier, a.log, user.ID, false)
	}
	return adminUserToWire(user), nil
}

func (a adminService) ListAuditLog(ctx context.Context, req *connect.Request[nommiev1.ListAuditLogRequest]) (*connect.Response[nommiev1.ListAuditLogResponse], error) {
	if _, err := callerAdmin(ctx); err != nil {
		return nil, err
	}
	size, after, err := adminPage(req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, err
	}
	records, err := a.admin.AuditLog(ctx, after, size+1)
	if err != nil {
		return nil, err
	}
	res := &nommiev1.ListAuditLogResponse{}
	if len(records) > size {
		records = records[:size]
		res.NextPageToken = encodeIDToken(records[size-1].ID)
	}
	res.Entries = make([]*nommiev1.AuditEntry, len(records))
	for i, record := range records {
		res.Entries[i] = auditEntryToWire(record)
	}
	return connect.NewResponse(res), nil
}

func (a adminService) GetDeployReport(ctx context.Context, _ *connect.Request[nommiev1.GetDeployReportRequest]) (*connect.Response[nommiev1.GetDeployReportResponse], error) {
	if _, err := callerAdmin(ctx); err != nil {
		return nil, err
	}
	report, found, err := a.admin.DeployReport(ctx)
	if err != nil {
		return nil, err
	}
	res := &nommiev1.GetDeployReportResponse{}
	if found {
		res.Report = deployReportToWire(report)
	}
	return connect.NewResponse(res), nil
}

// adminPage checks a page's size and reads its token: the id the page
// continues below, or zero for the first page.
func adminPage(pageSize int32, token string) (int, int64, error) {
	size := int(pageSize)
	if size < 1 || size > maxAdminPage {
		return 0, 0, apierror.New(nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, FieldParam, "page_size")
	}
	if token == "" {
		return size, 0, nil
	}
	after, err := decodeIDToken(token)
	if err != nil {
		return 0, 0, apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_INVALID_CURSOR)
	}
	return size, after, nil
}

// adminError gives the admin service's refusals their codes. target is the
// user id a grant or revoke named. An error that is none of them is returned
// as it is, and is answered as an internal fault.
func adminError(err error, target int64) error {
	var query admin.InvalidQueryError
	switch {
	case errors.Is(err, admin.ErrNotAdmin):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN)
	case errors.Is(err, admin.ErrOwnAdmin):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_CANNOT_REVOKE_OWN_ADMIN)
	case errors.Is(err, storage.ErrNoUser):
		// The caller was read for this request, so the user missing is the
		// one the request named.
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_USER_NOT_FOUND, "user_id", strconv.FormatInt(target, 10))
	case errors.As(err, &query):
		return invalid(err, "query")
	}
	return err
}

// An id token holds the id of the last user or audit entry of a page, in
// eight bytes. Both lists are ordered by id alone, which an identity column
// gives in the order the rows were made. As for the finished games' token,
// the caller is never told what it holds.
const idTokenBytes = 8

func encodeIDToken(id int64) string {
	return base64.RawURLEncoding.EncodeToString(binary.BigEndian.AppendUint64(nil, uint64(id)))
}

func decodeIDToken(token string) (int64, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, fmt.Errorf("decoding a page token: %w", err)
	}
	if len(b) != idTokenBytes {
		return 0, fmt.Errorf("a page token of %d bytes, want %d", len(b), idTokenBytes)
	}
	id := int64(binary.BigEndian.Uint64(b))
	if id < 1 {
		return 0, fmt.Errorf("a page token with id %d", id)
	}
	return id, nil
}
