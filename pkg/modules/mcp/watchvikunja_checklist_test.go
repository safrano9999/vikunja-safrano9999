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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWatchvikunjaChecklist(t *testing.T) {
	tests := []struct {
		name        string
		description string
		checked     bool
		expected    []watchItem
	}{
		{
			name:        "markdown indexes and checked filtering",
			description: "- [ ] ordinary\n- [x] 🦙 already done (done@example.org)\n- [ ] Verify 🦙 first+tag@example.org and second@example.net.\n  continued here\n",
			expected: []watchItem{{
				Index: 2,
				Text:  "Verify 🦙 first+tag@example.org and second@example.net. continued here",
				Emails: []string{
					"first+tag@example.org",
					"second@example.net",
				},
			}},
		},
		{
			name:        "checked items opt in",
			description: "- [X] 🦙 Done\n- [ ] No llama",
			checked:     true,
			expected: []watchItem{{
				Index:   0,
				Text:    "🦙 Done",
				Checked: true,
				Emails:  []string{},
			}},
		},
		{
			name:        "nested TipTap items and duplicate inputs",
			description: `<ul data-type="taskList"><li data-type="taskItem" data-checked="false"><label><input type="checkbox"></label><div><p>Parent without llama</p><ul data-type="taskList"><li data-type="taskItem" data-checked="false"><p>Child 🦙 a<span>@example.org</span></p></li></ul></div></li><li data-type="taskItem" data-checked="true"><p>🦙 checked</p></li></ul>`,
			expected: []watchItem{{
				Index:  1,
				Text:   "Child 🦙 a@example.org",
				Emails: []string{"a@example.org"},
			}},
		},
		{
			name:        "HTML inputs, entities, visible email only",
			description: `<ul><li><input type="checkbox">🦙 <a href="mailto:hidden@example.net">Visible</a> &amp; a&#64;example.org, A@example.org</li><li><input type="checkbox" checked="false">🦙 checked</li></ul>`,
			expected: []watchItem{{
				Index:  0,
				Text:   "🦙 Visible & a@example.org, A@example.org",
				Emails: []string{"a@example.org"},
			}},
		},
		{
			name:        "standalone HTML inputs",
			description: `<input type="checkbox">first 🦙 a@example.org<br><input type="checkbox" checked>second 🦙 b@example.org`,
			checked:     true,
			expected: []watchItem{
				{
					Index:  0,
					Text:   "first 🦙 a@example.org",
					Emails: []string{"a@example.org"},
				},
				{
					Index:   1,
					Text:    "second 🦙 b@example.org",
					Checked: true,
					Emails:  []string{"b@example.org"},
				},
			},
		},
		{
			name:        "fenced code and plain text are not checkboxes",
			description: "🦙 Not a checkbox\n\n```html\n<input type=\"checkbox\"> 🦙 code\n```\n\n- [ ] 🦙 Actual\n",
			expected: []watchItem{{
				Index:  0,
				Text:   "🦙 Actual",
				Emails: []string{},
			}},
		},
		{
			name:        "no matches is an empty array",
			description: "- [ ] just text\n- [x] 🦙 excluded",
			expected:    []watchItem{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := watchChecklist(tt.description, tt.checked)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, got)
		})
	}
}
