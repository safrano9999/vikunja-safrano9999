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

package models

import (
	"net/url"

	"code.vikunja.io/api/pkg/web"
	"xorm.io/xorm"
)

// PowermoveWebhookUpdate keeps optional target/secret edits in the same transaction as events.
type PowermoveWebhookUpdate struct {
	Webhook
	TargetURLPatch *string   `xorm:"-" json:"-"`
	EventsPatch    *[]string `xorm:"-" json:"-"`
	SecretPatch    *string   `xorm:"-" json:"-"`
	original       Webhook
}

func (w *PowermoveWebhookUpdate) CanUpdate(s *xorm.Session, a web.Auth) (bool, error) {
	allowed, err := w.Webhook.CanUpdate(s, a)
	if err != nil || !allowed {
		return allowed, err
	}
	found, err := lockingSession(s).ID(w.ID).Get(&w.original)
	if err != nil || !found {
		return false, err
	}
	if w.original.ProjectID != w.ProjectID || w.original.UserID != 0 {
		return false, nil
	}
	return true, nil
}

func (w *PowermoveWebhookUpdate) Update(s *xorm.Session, a web.Auth) error {
	w.Webhook = w.original
	if w.TargetURLPatch != nil {
		target, err := url.ParseRequestURI(*w.TargetURLPatch)
		if err != nil || target.Hostname() == "" || (target.Scheme != "http" && target.Scheme != "https") {
			return InvalidFieldError([]string{"target_url"})
		}
		w.TargetURL = *w.TargetURLPatch
	}
	if w.EventsPatch != nil {
		w.Events = *w.EventsPatch
	}
	if err := w.Webhook.Update(s, a); err != nil {
		return err
	}
	columns := []string{}
	if w.TargetURLPatch != nil {
		columns = append(columns, "target_url")
	}
	if w.SecretPatch != nil {
		w.Secret = *w.SecretPatch
		columns = append(columns, "secret")
	}
	if len(columns) > 0 {
		if _, err := s.ID(w.ID).Cols(columns...).Update(&w.Webhook); err != nil {
			return err
		}
	}
	w.maskCredentials()
	return nil
}
