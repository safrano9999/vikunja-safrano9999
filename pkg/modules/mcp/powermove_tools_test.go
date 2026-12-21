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
	"net/http"
	"testing"

	"code.vikunja.io/api/pkg/log"
	"code.vikunja.io/api/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPowermoveActionsEnforceEachRouteScope(t *testing.T) {
	m, ctx := newTestCaller(t)
	called := false
	m.tools().addPowermoveTool("powermove_probe", "Probe", `{"type":"object","required":["action"],"additionalProperties":false,"properties":{"action":{"type":"string","enum":["read","write"]}}}`, []powermoveAction{

		{
			name:       "read",
			operations: []string{"things-read"},
			handler: func(context.Context,
				map[string]json.RawMessage) (any,
				error) {
				called = true
				return map[string]any{"ok": true}, nil
			},
		},

		{
			name: "write",
			operations: []string{
				"things-read",
				"things-create",
			},
			handler: func(context.Context,
				map[string]json.RawMessage) (any,
				error) {
				called = true
				return nil, nil
			},
		},
	})
	m.authorize = func(_ *models.APIToken, _ string, method string) bool { return method == http.MethodGet }
	_, err := m.callTool(ctx, "powermove_probe", json.RawMessage(`{"action":"read"}`))
	require.NoError(t, err)
	assert.True(t, called)
	called = false
	_, err = m.callTool(ctx, "powermove_probe", json.RawMessage(`{"action":"write"}`))
	require.ErrorContains(t, err, "403")
	assert.False(t, called)
	_, err = m.callTool(ctx, "powermove_probe", json.RawMessage(`{"action":"unknown"}`))
	require.Error(t, err)
	assert.False(t, called)
}

func TestPowermoveRequestPreservesCallerAndErrors(t *testing.T) {
	m, ctx := newTestCaller(t)
	rec, err := m.powermoveRequest(ctx, "things-list", map[string]json.RawMessage{"q": json.RawMessage(`"powermove"`)}, nil, "")
	require.NoError(t, err)
	result, err := parseResponse(rec)
	require.NoError(t, err)
	assert.Equal(t, "Bearer tk_test", echoResult(t, result)["auth"])
	_, err = m.powermoveRequest(ctx, "things-read", map[string]json.RawMessage{"id": json.RawMessage(`404`)}, nil, "")
	require.ErrorContains(t, err, "404")
	_, err = m.powermoveRequest(ctx, "missing", nil, nil, "")
	require.ErrorContains(t, err, "403")
}

func TestPowermoveDomainErrors(t *testing.T) {
	log.InitLogger()
	require.NoError(t, powermoveDomainError(nil))
	require.ErrorContains(t, powermoveDomainError(models.ErrGenericForbidden{}), "403")
	err := powermoveDomainError(errors.New("internal-secret-detail"))
	require.ErrorContains(t, err, "500")
	assert.NotContains(t, err.Error(), "internal-secret-detail")
}
