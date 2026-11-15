// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package apiv2

import (
	"context"
	"fmt"
	"net/http"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/web"
	"code.vikunja.io/api/pkg/web/handler"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/conditional"
	"xorm.io/xorm"
)

func init() { AddRouteRegistrar(RegisterPowermoveRoutes) }

func RegisterPowermoveRoutes(api huma.API) {
	tags := []string{"powermoves"}
	Register(api, huma.Operation{
		OperationID: "powermoves-list",
		Summary:     "List personal Powermoves",
		Description: "Only the authenticated owner's definitions are returned; no task data is embedded.",
		Method:      http.MethodGet,
		Path:        "/powermoves",
		Tags:        tags,
	}, powermovesList)
	Register(api, huma.Operation{
		OperationID: "powermoves-create",
		Summary:     "Create a custom Powermove",
		Description: "Evaluates existing task filters and stores deduplicated references. Ownership and version are assigned by the server.",
		Method:      http.MethodPost,
		Path:        "/powermoves",
		Tags:        tags,
	}, powermovesCreate)
	Register(api, huma.Operation{
		OperationID:   "powermoves-default",
		Summary:       "Get or create the personal default",
		Description:   "One immutable default per user: open, non-archived, readable tasks ordered by ascending ID. Its position remains mutable.",
		Method:        http.MethodPost,
		Path:          "/powermoves/default",
		Tags:          tags,
		DefaultStatus: http.StatusOK,
	}, powermovesDefault)
	Register(api, huma.Operation{
		OperationID: "powermoves-read",
		Summary:     "Read a personal Powermove",
		Description: "Owner only. Returns the current version for subsequent changes and an ETag for conditional reads.",
		Method:      http.MethodGet,
		Path:        "/powermoves/{id}",
		Tags:        tags,
	}, powermovesRead)
	Register(api, huma.Operation{
		OperationID: "powermoves-update",
		Summary:     "Update a custom Powermove",
		Description: "Replaces name and selection, retains overrides and cursor identity, and refreshes membership. Requires the current version; stale writes return 409. Default definitions are immutable.",
		Method:      http.MethodPut,
		Path:        "/powermoves/{id}",
		Tags:        tags,
	}, powermovesUpdate)
	Register(api, huma.Operation{
		OperationID: "powermoves-delete",
		Summary:     "Delete a custom Powermove",
		Description: "Deletes only the owner's definition and references. Requires version. The default cannot be deleted. Tasks remain unchanged.",
		Method:      http.MethodDelete,
		Path:        "/powermoves/{id}",
		Tags:        tags,
	}, powermovesDelete)
	Register(api, huma.Operation{
		OperationID: "powermoves-members",
		Summary:     "Read live Powermove membership",
		Description: "Returns task IDs in current order, paginated. Applies live filters and rights, then overrides; does not write or move the cursor. Selections over 10000 references return 413.",
		Method:      http.MethodGet,
		Path:        "/powermoves/{id}/members",
		Tags:        tags,
	}, powermovesMembers)
	Register(api, huma.Operation{
		OperationID: "powermoves-cursor",
		Summary:     "Read the current Powermove task",
		Description: "Returns at most one task. If the selected task is no longer a readable member, needs_position is true and no replacement is chosen.",
		Method:      http.MethodGet,
		Path:        "/powermoves/{id}/cursor",
		Tags:        tags,
	}, powermovesCursor)
	Register(api, huma.Operation{
		OperationID:   "powermoves-control",
		Summary:       "Control a personal Powermove",
		Description:   "Versioned refresh, membership, sort, shuffle and cursor operations. Set checks one ID without enumerating the list. Advance evaluates live membership and returns one task. At the end it reports Runde abgeschlossen and returns to the beginning (smallest open ID in the default). Tasks are never edited.",
		Method:        http.MethodPost,
		Path:          "/powermoves/{id}/control",
		Tags:          tags,
		DefaultStatus: http.StatusOK,
	}, powermovesControl)
}

type powermoveListBody struct{ Body Paginated[*models.Powermove] }
type powermoveReadBody struct {
	models.Powermove
	MaxPermission models.Permission `json:"max_permission" readOnly:"true" doc:"The owner has admin permission over this definition, independently of task write permissions."`
}

func powermovesList(ctx context.Context, in *ListParams) (*powermoveListBody, error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	result, _, total, err := handler.DoReadAll(ctx, &models.Powermove{}, a, in.Q, in.Page, in.PerPage)
	if err != nil {
		return nil, translateDomainError(err)
	}
	items, ok := result.([]*models.Powermove)
	if !ok {
		return nil, fmt.Errorf("Powermove.ReadAll returned %T", result)
	}
	return &powermoveListBody{Body: NewPaginated(items, total, in.Page, in.PerPage)}, nil
}

func powermovesCreate(ctx context.Context, in *struct{ Body models.Powermove }) (*singleBody[models.Powermove], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	if err := handler.DoCreate(ctx, &in.Body, a); err != nil {
		return nil, translateDomainError(err)
	}
	return &singleBody[models.Powermove]{Body: &in.Body}, nil
}

func powermovesDefault(ctx context.Context, _ *struct{}) (*singleBody[models.Powermove], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	s := db.NewSession()
	defer s.Close()
	p, err := models.DefaultPowermove(s, a)
	if err != nil {
		_ = s.Rollback()
		return nil, translateDomainError(err)
	}
	if err := s.Commit(); err != nil {
		return nil, translateDomainError(err)
	}
	return &singleBody[models.Powermove]{Body: p}, nil
}

func powermovesRead(ctx context.Context, in *struct {
	ID int64 `path:"id" minimum:"1"`
	conditional.Params
}) (*singleReadBody[powermoveReadBody], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	p := &models.Powermove{ID: in.ID}
	permission, err := handler.DoReadOne(ctx, p, a)
	if err != nil {
		return nil, translateDomainError(err)
	}
	body := &powermoveReadBody{
		Powermove:     *p,
		MaxPermission: models.Permission(permission),
	}
	return conditionalReadResponse(&in.Params, body, p.Updated, permission)
}

func powermovesUpdate(ctx context.Context, in *struct {
	ID   int64 `path:"id" minimum:"1"`
	Body powermoveReadBody
}) (*singleBody[models.Powermove], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	in.Body.ID = in.ID
	if err := handler.DoUpdate(ctx, &in.Body.Powermove, a); err != nil {
		return nil, translateDomainError(err)
	}
	return &singleBody[models.Powermove]{Body: &in.Body.Powermove}, nil
}

func powermovesDelete(ctx context.Context, in *struct {
	ID      int64 `path:"id" minimum:"1"`
	Version int64 `query:"version" required:"true" minimum:"1" doc:"Current version; stale deletes return 409."`
}) (*emptyBody, error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	if err := handler.DoDelete(ctx, &models.Powermove{ID: in.ID, Version: in.Version}, a); err != nil {
		return nil, translateDomainError(err)
	}
	return &emptyBody{}, nil
}

func readablePowermove(s *xorm.Session, a web.Auth, id int64) (*models.Powermove, error) {
	p := &models.Powermove{ID: id}
	can, _, err := p.CanRead(s, a)
	if err != nil {
		return nil, err
	}
	if !can {
		return nil, models.ErrGenericForbidden{}
	}
	if err := p.ReadOne(s, a); err != nil {
		return nil, err
	}
	return p, nil
}

type powermoveMembersBody struct{ Body Paginated[int64] }

func powermovesMembers(ctx context.Context, in *struct {
	ID int64 `path:"id" minimum:"1"`
	ListParams
}) (*powermoveMembersBody, error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	s := db.NewReadSession()
	defer s.Close()
	p, err := readablePowermove(s, a, in.ID)
	if err != nil {
		return nil, translateDomainError(err)
	}
	tasks, err := p.Members(s, a)
	if err != nil {
		return nil, translateDomainError(err)
	}
	page, perPage := in.Page, in.PerPage
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 50
	}
	start := min((page-1)*perPage, len(tasks))
	end := min(start+perPage, len(tasks))
	ids := make([]int64, 0, end-start)
	for _, task := range tasks[start:end] {
		ids = append(ids, task.ID)
	}
	return &powermoveMembersBody{Body: NewPaginated(ids, int64(len(tasks)), page, perPage)}, nil
}

func powermovesCursor(ctx context.Context, in *struct {
	ID int64 `path:"id" minimum:"1"`
}) (*singleBody[models.PowermoveCursor], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	s := db.NewReadSession()
	defer s.Close()
	p, err := readablePowermove(s, a, in.ID)
	if err != nil {
		return nil, translateDomainError(err)
	}
	state, err := p.Cursor(s, a)
	if err != nil {
		return nil, translateDomainError(err)
	}
	return &singleBody[models.PowermoveCursor]{Body: state}, nil
}

func powermovesControl(ctx context.Context, in *struct {
	ID   int64 `path:"id" minimum:"1"`
	Body models.PowermoveControl
}) (*singleBody[models.PowermoveCursor], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	s := db.NewSession()
	defer s.Close()
	p, err := readablePowermove(s, a, in.ID)
	if err != nil {
		return nil, translateDomainError(err)
	}
	state, err := p.Control(s, a, &in.Body)
	if err != nil {
		_ = s.Rollback()
		return nil, translateDomainError(err)
	}
	if err := s.Commit(); err != nil {
		return nil, translateDomainError(err)
	}
	return &singleBody[models.PowermoveCursor]{Body: state}, nil
}
