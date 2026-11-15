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
)

func init() {
	powermoveRegistrars = append(powermoveRegistrars, func(m *Module) {
		actions := []powermoveAction{}
		for _, name := range []string{
			"create",
			"delete",
		} {

			operation := "subscriptions-" + name
			actions = append(actions,
				powermoveAction{

					name: name,

					operations: []string{operation},

					handler: func(ctx context.Context,
						args map[string]json.RawMessage) (any,
						error) {
						params := map[string]json.RawMessage{

							"entity": args["entity"],

							"entityID": args["entity_id"],
						}
						rec, err := m.powermoveRequest(ctx, operation, params, nil, "")
						if err != nil {
							return nil, err
						}
						return parseResponse(rec)
					},
				})
		}
		m.addPowermoveTool("powermove_follow", "Create or delete the authenticated user's task/project notification subscription. Existing read permissions, inherited subscriptions and opt-out rules apply. This changes the human user's notification settings.", `{
			"type":"object","additionalProperties":false,"required":["action","entity","entity_id"],
			"properties":{
				"action":{"type":"string","enum":["create","delete"]},
				"entity":{"type":"string","enum":["task","project"]},
				"entity_id":{"type":"integer","minimum":1}
			}
		}`, actions)
	})
}
