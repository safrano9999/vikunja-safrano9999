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
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/ThreeDotsLabs/watermill/message"
)

// NewReceiver returns a handler which acknowledges only after Publish succeeds.
// Use a durable publisher and deduplicate downstream by the stable message UUID.
func NewReceiver(secret []byte, publisher message.Publisher, topic string, maxBytes int64) (http.Handler, error) {
	if len(secret) == 0 || publisher == nil || topic == "" || maxBytes <= 0 {
		return nil, errors.New("powermove_hooks requires a signing secret, publisher, topic and positive body limit")
	}
	key := append([]byte(nil), secret...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
		if err != nil {
			http.Error(w, "webhook body exceeds the limit or cannot be read", http.StatusRequestEntityTooLarge)
			return
		}
		signature, err := hex.DecodeString(r.Header.Get("X-Vikunja-Signature"))
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write(body)
		if err != nil || !hmac.Equal(signature, mac.Sum(nil)) {
			http.Error(w, "invalid webhook signature", http.StatusUnauthorized)
			return
		}
		var event struct {
			Name string          `json:"event_name"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(body, &event) != nil || event.Name == "" || len(event.Data) == 0 {
			http.Error(w, "invalid webhook event", http.StatusBadRequest)
			return
		}
		// Vikunja retries the same raw event body, which currently has no event ID.
		digest := sha256.Sum256(body)
		msg := message.NewMessage(hex.EncodeToString(digest[:]), body)
		msg.Metadata.Set("event_name", event.Name)
		if err := publisher.Publish(topic, msg); err != nil {
			http.Error(w, "queue handoff failed", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}), nil
}
