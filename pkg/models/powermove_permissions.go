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
	"net/http"

	"code.vikunja.io/api/pkg/user"
	"code.vikunja.io/api/pkg/web"
	"xorm.io/builder"
	"xorm.io/xorm"
)

func (p *Powermove) canAccess(s *xorm.Session, a web.Auth) (bool, error) {
	if _, ok := a.(*user.User); !ok {
		return false, nil
	}
	stored := &Powermove{}
	found, err := s.Where(builder.Eq{
		"id":       p.ID,
		"owner_id": a.GetID(),
	}).Get(stored)
	if err != nil {
		return false, err
	}
	if !found {
		return false, ErrPowermove{
			Status:  http.StatusNotFound,
			Message: "Powermove not found",
		}
	}
	stored.normalize()
	p.loaded = stored
	return true, nil
}

func (p *Powermove) CanRead(s *xorm.Session, a web.Auth) (bool, int, error) {
	can, err := p.canAccess(s, a)
	return can, int(PermissionAdmin), err
}
func (p *Powermove) CanUpdate(s *xorm.Session, a web.Auth) (bool, error) { return p.canAccess(s, a) }
func (p *Powermove) CanDelete(s *xorm.Session, a web.Auth) (bool, error) { return p.canAccess(s, a) }
func (*Powermove) CanCreate(_ *xorm.Session, a web.Auth) (bool, error) {
	_, ok := a.(*user.User)
	return ok, nil
}
