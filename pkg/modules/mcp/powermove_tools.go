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

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"

	"code.vikunja.io/api/pkg/log"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/humabridge"
	apiv2 "code.vikunja.io/api/pkg/routes/api/v2"
	"code.vikunja.io/api/pkg/web"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/jsonschema-go/jsonschema"
)

var powermoveRegistrars []func(*Module, *toolset)

func (m *Module) installPowermoveExtensions(set *toolset) {
	set.powermoveOperations = make(map[string]*huma.Operation)
	for _, item := range m.api.OpenAPI().Paths {
		if item == nil {
			continue
		}
		for _, op := range []*huma.Operation{
			item.Get,
			item.Post,
			item.Put,
			item.Patch,
			item.Delete,
		} {
			if op != nil {
				set.powermoveOperations[op.OperationID] = op
			}
		}
	}
	for _, register := range powermoveRegistrars {
		register(m, set)
	}
	sort.Slice(set.order, func(i, j int) bool { return set.order[i].name < set.order[j].name })
}

func (set *toolset) addPowermoveTool(name, description, schemaJSON string, actions []powermoveAction) {
	var schema jsonschema.Schema
	if err := json.Unmarshal([]byte(schemaJSON), &schema); err != nil {
		panic(err)
	}
	if _, exists := set.index[name]; exists {
		panic("duplicate MCP tool: " + name)
	}
	t := &tool{

		name: name,

		description: description,

		typed: true,

		spec: mustResolveSpec(name,
			&schema),

		op: &huma.Operation{
			OperationID: name,
			Tags:        []string{"powermove"},
		},

		powermoveActions: actions,
	}
	set.index[name] = t
	set.order = append(set.order, t)
}

func (m *Module) powermoveActionAllowed(action powermoveAction, token *models.APIToken) bool {
	if token == nil || len(action.operations) == 0 {
		return false
	}
	for _, id := range action.operations {
		op := m.tools().powermoveOperations[id]
		if op == nil || !m.authorize(token, apiv2.GroupPrefix+echoPath(op.Path), op.Method) {
			return false
		}
	}
	return true
}

func (m *Module) callPowermoveAction(ctx context.Context, t *tool, token *models.APIToken, args map[string]json.RawMessage) (any, error) {
	var name string
	if raw, exists := args["action"]; exists {
		if err := json.Unmarshal(raw, &name); err != nil {
			return nil, err
		}
	}
	for _, action := range t.powermoveActions {
		if action.name != name {
			continue
		}
		if !m.powermoveActionAllowed(action, token) {
			return nil, fmt.Errorf("403 Forbidden: %w", errScopeDenied)
		}
		result, err := action.handler(ctx, args)
		if err == nil {
			if usageErr := models.RecordAPITokenUse(ctx, token); usageErr != nil {
				log.Errorf("[mcp] could not dispatch api token used event: %s", usageErr)
			}
		}
		return result, err
	}
	return nil, fmt.Errorf("400 Bad Request: unknown action for %s", t.name)
}

// Every extension dispatch retains the original caller and the v2 route's permission checks.
func (m *Module) powermoveRequest(ctx context.Context, operation string, params map[string]json.RawMessage, body io.Reader, contentType string) (*httptest.ResponseRecorder, error) {
	ec := humabridge.EchoContextFrom(ctx)
	if ec == nil {
		return nil, errNoCaller
	}
	token := tokenFrom(ec)
	action := powermoveAction{operations: []string{operation}}
	if !m.powermoveActionAllowed(action, token) {
		return nil, fmt.Errorf("403 Forbidden: %w", errScopeDenied)
	}
	op := m.tools().powermoveOperations[operation]
	spec := &toolSpec{params: make(map[string]*huma.Param)}
	for _, p := range op.Parameters {
		spec.params[p.Name] = p
	}
	t := &tool{
		op:   op,
		spec: spec,
	}
	req, err := t.newRequest(ctx, ec, params)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Body = io.NopCloser(body)
		req.ContentLength = -1
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	m.api.Adapter().ServeHTTP(rec, req)
	if rec.Code >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("%s", errorText(rec))
	}
	return rec, nil
}

func powermoveDomainError(err error) error {
	if err == nil {
		return nil
	}
	var domain web.HTTPErrorProcessor
	if errors.As(err, &domain) {
		detail := domain.HTTPError()
		return fmt.Errorf("%d %s: %s", detail.HTTPCode, http.StatusText(detail.HTTPCode), detail.Message)
	}
	log.Errorf("[powermove] operation failed: %s", err)
	return fmt.Errorf("500 Internal Server Error: Powermove operation failed")
}
