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

package powermovehooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testPublisher struct {
	messages []*message.Message
	err      error
}

func (p *testPublisher) Publish(_ string, messages ...*message.Message) error {
	if p.err != nil {
		return p.err
	}
	p.messages = append(p.messages, messages...)
	return nil
}

func (*testPublisher) Close() error { return nil }

func TestPowermoveHooksReceiver(t *testing.T) {
	secret := []byte("receiver-test-secret")
	publisher := &testPublisher{}
	handler, err := NewReceiver(secret, publisher, "agent-jobs", 1024)
	require.NoError(t, err)
	body := `{"event_name":"task.updated","time":"2026-11-14T00:00:00Z","data":{"task":{"id":1,"done":true}}}`
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(body))
	signature := hex.EncodeToString(mac.Sum(nil))
	call := func(payload, signature string) int {
		req := httptest.NewRequest(http.MethodPost, "/hooks", strings.NewReader(payload))
		req.Header.Set("X-Vikunja-Signature", signature)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Code
	}
	assert.Equal(t, http.StatusAccepted, call(body, signature))
	assert.Equal(t, http.StatusAccepted, call(body, signature))
	require.Len(t, publisher.messages, 2)
	assert.Equal(t, publisher.messages[0].UUID, publisher.messages[1].UUID)
	assert.Equal(t, body, string(publisher.messages[0].Payload))
	assert.Equal(t, "task.updated", publisher.messages[0].Metadata.Get("event_name"))
	assert.Equal(t, http.StatusUnauthorized, call(body, "bad"))
	assert.Equal(t, http.StatusUnauthorized, call(body+" ", signature))
	assert.Equal(t, http.StatusRequestEntityTooLarge, call(strings.Repeat("x", 1025), signature))
	assert.Len(t, publisher.messages, 2)
	publisher.err = errors.New("queue unavailable")
	assert.Equal(t, http.StatusServiceUnavailable, call(body, signature))
}
