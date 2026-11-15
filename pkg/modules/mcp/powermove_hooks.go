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
	"bytes"
	"context"
	"encoding/json"
	"io"

	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/auth"
	"code.vikunja.io/api/pkg/web/handler"
)

func init() {
	powermoveRegistrars = append(powermoveRegistrars, func(m *Module) {
		actions := []powermoveAction{}
		for _, pair := range [][2]string{{"list", "webhooks-list"}, {"create", "webhooks-create"}, {"update", "webhooks-update"}, {"delete", "webhooks-delete"}, {"events", "webhooks-events-list"}} {

			action,
				operation := pair[0],
				pair[1]
			actions = append(actions,
				powermoveAction{

					name: action,

					operations: []string{operation},

					handler: func(ctx context.Context,
						args map[string]json.RawMessage) (any,
						error) {
						return m.powermoveHooks(ctx, operation, args)
					},
				})
		}
		m.addPowermoveTool("powermove_hooks", "Manage project webhooks for agent handoffs. Actions list/create/update/delete require project_id and project write access. events returns supported event names. Update changes only supplied fields. Secrets are write-only. Existing route scopes apply per action.", `{
   "type":"object","additionalProperties":false,"required":["action"],
   "properties":{
    "action":{"type":"string","enum":["list","create","update","delete","events"]},
    "project_id":{"type":"integer","minimum":1},
    "webhook_id":{"type":"integer","minimum":1},
    "target_url":{"type":"string","minLength":1},
    "events":{"type":"array","items":{"type":"string"},"minItems":1,"uniqueItems":true},
    "secret":{"type":"string","description":"HMAC signing secret. Empty string clears it on update."},
    "page":{"type":"integer","minimum":1},
    "per_page":{"type":"integer","minimum":1},
    "powermove_offset":{"type":"integer","minimum":0}
   },
   "oneOf":[
    {"properties":{"action":{"const":"events"}}},
    {"properties":{"action":{"const":"list"}},"required":["project_id"]},
    {"properties":{"action":{"const":"create"}},"required":["project_id","target_url","events"]},
    {"properties":{"action":{"const":"update"}},"required":["project_id","webhook_id"],"anyOf":[{"required":["target_url"]},{"required":["events"]},{"required":["secret"]}]},
    {"properties":{"action":{"const":"delete"}},"required":["project_id","webhook_id"]}
   ]
  }`, actions)
	})
}

func (m *Module) powermoveHooks(ctx context.Context, operation string, args map[string]json.RawMessage) (any, error) {
	if operation == "webhooks-update" {
		return powermoveHooksUpdate(ctx, args)
	}
	params := make(map[string]json.RawMessage)
	for input, parameter := range map[string]string{
		"project_id": "project",
		"webhook_id": "webhook",
		"page":       "page",
		"per_page":   "per_page",
	} {

		if value,
			exists := args[input]; exists {
			params[parameter] = value
		}
	}
	var body io.Reader
	if operation == "webhooks-create" {
		fields := make(map[string]json.RawMessage)
		for _, name := range []string{
			"target_url",
			"events",
			"secret",
		} {

			if value,
				exists := args[name]; exists {
				fields[name] = value
			}
		}
		encoded, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	rec, err := m.powermoveRequest(ctx, operation, params, body, "application/json")
	if err != nil {
		return nil, err
	}
	return parseResponse(rec)
}

func powermoveHooksUpdate(ctx context.Context, args map[string]json.RawMessage) (any, error) {
	var input struct {
		ProjectID int64     `json:"project_id"`
		WebhookID int64     `json:"webhook_id"`
		TargetURL *string   `json:"target_url"`
		Events    *[]string `json:"events"`
		Secret    *string   `json:"secret"`
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(encoded, &input); err != nil {
		return nil, err
	}
	caller, err := auth.GetAuthFromContext(ctx)
	if err != nil {
		return nil, powermoveDomainError(err)
	}
	update := &models.PowermoveWebhookUpdate{

		Webhook: models.Webhook{
			ID:        input.WebhookID,
			ProjectID: input.ProjectID,
		},

		TargetURLPatch: input.TargetURL,

		EventsPatch: input.Events,

		SecretPatch: input.Secret,
	}
	if err = handler.DoUpdate(ctx, update, caller); err != nil {
		return nil, powermoveDomainError(err)
	}
	return &update.Webhook, nil
}
