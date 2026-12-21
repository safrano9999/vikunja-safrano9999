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
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPowermoveBudgetContinuation(t *testing.T) {
	m := &Module{powermoveBudgetBytes: 1800}
	items := []any{}
	links := []any{}
	for i := 0; i < 17; i++ {
		links = append(links, map[string]any{"id": i})
		items = append(items, map[string]any{
			"id": i,
			"title": strings.Repeat("\"ä",
				20),
		})
	}
	envelope := map[string]any{
		"items":       items,
		"web_links":   links,
		"page":        1,
		"per_page":    17,
		"total":       17,
		"total_pages": 1,
	}
	raw := json.RawMessage(`{"project":1,"per_page":17,"fields":["id","title"]}`)
	all := []any{}
	for step := 0; step < 20; step++ {
		value, err := m.powermoveBudgetResponse(raw, envelope)
		require.NoError(t, err)
		out := value.(map[string]any)
		response, err := powermoveResult(out)
		require.NoError(t, err)
		encoded, err := json.Marshal(response)
		require.NoError(t, err)
		require.LessOrEqual(t, len(encoded)+256, 1800)
		part := out["items"].([]any)
		require.NotEmpty(t, part)
		assert.Equal(t, links[len(all):len(all)+len(part)], out["web_links"])
		all = append(all, part...)
		assert.Equal(t, len(part), out["returned_count"])
		assert.Equal(t, 17, out["total"])
		if out["next_arguments"] == nil {
			break
		}
		assert.Equal(t, true, out["truncated"])
		raw, err = json.Marshal(out["next_arguments"])
		require.NoError(t, err)
	}
	assert.Equal(t, items, all)
}

func TestPowermoveBudgetPageAndOversize(t *testing.T) {
	m := &Module{powermoveBudgetBytes: 20480}
	input := map[string]any{
		"items":       []any{map[string]any{"id": 1}},
		"page":        1,
		"per_page":    1,
		"total":       2,
		"total_pages": 2,
	}
	value, err := m.powermoveBudgetResponse(json.RawMessage(`{"q":"work"}`), input)
	require.NoError(t, err)
	out := value.(map[string]any)
	assert.Equal(t, 2, out["next_page"])
	args := out["next_arguments"].(map[string]json.RawMessage)
	assert.JSONEq(t, `"work"`, string(args["q"]))
	assert.JSONEq(t, `0`, string(args[powermoveBudgetOffset]))
	input["items"] = []any{map[string]any{
		"description": strings.Repeat("x",
			20480),
	}}
	_, err = m.powermoveBudgetResponse(nil, input)
	require.ErrorContains(t, err, "413")
	_, err = m.powermoveBudgetResponse(json.RawMessage(`{"powermove_offset":-1}`), input)
	require.ErrorContains(t, err, "400")
	input["items"] = []any{}
	input["total_pages"] = 0
	value, err = m.powermoveBudgetResponse(nil, input)
	require.NoError(t, err)
	assert.Nil(t, value.(map[string]any)["next_arguments"])
}

func TestPowermoveBudgetEnvironment(t *testing.T) {
	for _, input := range []string{
		"",
		"0",
		"-1",
		"bad",
	} {

		t.Setenv("VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES",
			input)
		assert.Equal(t,
			20480,
			powermoveBudgetLimit())
	}
	t.Setenv("VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES", "12345")
	assert.Equal(t, 12345, powermoveBudgetLimit())
}
