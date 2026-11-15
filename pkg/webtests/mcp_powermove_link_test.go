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

package webtests

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMCP_PowermoveLink(t *testing.T) {
	c := newMCPClient(t, mcpFullToken)
	var result map[string]any
	toolResultJSON(t, c.callTool("tasks_read", map[string]any{

		"task":   1,
		"fields": []string{"title"},
	}), &result)
	assert.Equal(t, "/tasks/1", result["link"])
	assert.NotContains(t, result, "id")
	assert.NotContains(t, result, "web_links")
	var listed struct {
		Items []map[string]any `json:"items"`
	}
	toolResultJSON(t, c.callTool("tasks_list", map[string]any{

		"per_page": 2,
		"sort_by":  []string{"id"},
		"fields":   []string{"title"},

		"web_ui_bases": []map[string]string{{
			"label": "vpn",
			"url":   "https://example.org/vikunja",
		}},
	}), &listed)
	for _, item := range listed.Items {
		assert.Contains(t, item["link"], "/tasks/")
		assert.NotEmpty(t, item["web_links"])
	}
	toolResultJSON(t, c.callTool("tasks_create", map[string]any{
		"project": 1,
		"title":   "Powermove link",
	}), &result)
	assert.Contains(t, result["link"], "/tasks/")
}
