// Copyright 2026 Schwarz Digits Cloud GmbH & Co. KG
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package pubsub_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/onsi/gomega"

	"github.com/stackitcloud/pubsub-sdk-go/pkg/pubsub"
)

type stubRoundTripper func(*http.Request) *http.Response

func (f stubRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r), nil
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

// Plain Go test so it runs without the Ginkgo suite's environment (BeforeSuite).
func TestWire(t *testing.T) {
	payload := []byte("Hello, Stackit!\x00\xff")
	wire := base64.StdEncoding.EncodeToString(payload)

	t.Run("base64-encodes published payloads exactly once", func(t *testing.T) {
		g := gomega.NewWithT(t)
		var requestBody []byte
		rt := stubRoundTripper(func(r *http.Request) *http.Response {
			requestBody, _ = io.ReadAll(r.Body)
			return jsonResponse(http.StatusNoContent, "")
		})
		publisher := pubsub.NewPublisher(uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		g.Expect(publisher.Publish(context.Background(), [][]byte{payload})).To(gomega.Succeed())

		g.Expect(requestBody).To(gomega.MatchJSON(`{"messages":[{"data":"` + wire + `"}]}`))
	})

	t.Run("returns the original bytes for pulled messages", func(t *testing.T) {
		g := gomega.NewWithT(t)
		rt := stubRoundTripper(func(*http.Request) *http.Response {
			return jsonResponse(http.StatusOK, `{"messages":[{"ackId":"a","createTime":"2026-01-01T00:00:00Z","data":"`+wire+`","deliveryAttempts":1}]}`)
		})
		subscriber := pubsub.NewSubscriber(uuid.New(), uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		messages, err := subscriber.Pull(context.Background())

		g.Expect(err).ToNot(gomega.HaveOccurred())
		g.Expect(messages).To(gomega.HaveLen(1))
		g.Expect(messages[0].Bytes()).To(gomega.Equal(payload))
		str, err := messages[0].DecodeString()
		g.Expect(err).ToNot(gomega.HaveOccurred())
		g.Expect(str).To(gomega.Equal(string(payload)))
	})

	t.Run("returns an error for a non-JSON pull response", func(t *testing.T) {
		g := gomega.NewWithT(t)
		rt := stubRoundTripper(func(*http.Request) *http.Response {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/html"}},
				Body:       io.NopCloser(bytes.NewBufferString("<html>gateway page</html>")),
			}
		})
		subscriber := pubsub.NewSubscriber(uuid.New(), uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		var messages pubsub.PullMessages
		var err error
		g.Expect(func() { messages, err = subscriber.Pull(context.Background()) }).ToNot(gomega.Panic())

		g.Expect(messages).To(gomega.BeNil())
		var apiErr *pubsub.APIError
		g.Expect(errors.As(err, &apiErr)).To(gomega.BeTrue())
		g.Expect(apiErr.StatusCode).To(gomega.Equal(http.StatusOK))
		g.Expect(apiErr.Msg).To(gomega.ContainSubstring("gateway page"))
	})

	t.Run("maps 400 on publish with too many messages to non-transient APIError", func(t *testing.T) {
		g := gomega.NewWithT(t)
		rt := stubRoundTripper(func(*http.Request) *http.Response {
			return jsonResponse(http.StatusBadRequest, `{"error": "Too many messages: 33 exceeds maximum of 32"}`)
		})
		publisher := pubsub.NewPublisher(uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		messages := make([][]byte, 33)
		for i := range messages {
			messages[i] = payload
		}

		err := publisher.Publish(context.Background(), messages)
		var apiErr *pubsub.APIError
		g.Expect(errors.As(err, &apiErr)).To(gomega.BeTrue())
		g.Expect(apiErr.StatusCode).To(gomega.Equal(http.StatusBadRequest))
		g.Expect(apiErr.IsBadRequest()).To(gomega.BeTrue())
		g.Expect(apiErr.IsTransient()).To(gomega.BeFalse())
		g.Expect(apiErr.Error()).To(gomega.ContainSubstring("Too many messages"))
	})

	t.Run("maps 400 on ack and nack to non-transient APIError", func(t *testing.T) {
		g := gomega.NewWithT(t)
		rt := stubRoundTripper(func(*http.Request) *http.Response {
			return jsonResponse(http.StatusBadRequest, `{"error":"invalid ackIds"}`)
		})
		subscriber := pubsub.NewSubscriber(uuid.New(), uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		for _, err := range []error{
			subscriber.Ack(context.Background(), []string{"bad"}),
			subscriber.Nack(context.Background(), []string{"bad"}),
		} {
			var apiErr *pubsub.APIError
			g.Expect(errors.As(err, &apiErr)).To(gomega.BeTrue())
			g.Expect(apiErr.StatusCode).To(gomega.Equal(http.StatusBadRequest))
			g.Expect(apiErr.Msg).To(gomega.Equal("invalid ackIds"))
			g.Expect(apiErr.IsBadRequest()).To(gomega.BeTrue())
			g.Expect(apiErr.IsTransient()).To(gomega.BeFalse())
		}
	})

	t.Run("maps 401 to non-transient unauthorized APIError", func(t *testing.T) {
		g := gomega.NewWithT(t)
		rt := stubRoundTripper(func(*http.Request) *http.Response {
			return jsonResponse(http.StatusUnauthorized, `{"error":"Error validating token"}`)
		})
		publisher := pubsub.NewPublisher(uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		err := publisher.Publish(context.Background(), [][]byte{payload})
		var apiErr *pubsub.APIError
		g.Expect(errors.As(err, &apiErr)).To(gomega.BeTrue())
		g.Expect(apiErr.StatusCode).To(gomega.Equal(http.StatusUnauthorized))
		g.Expect(apiErr.Msg).To(gomega.Equal("Error validating token"))
		g.Expect(apiErr.IsUnauthorized()).To(gomega.BeTrue())
		g.Expect(apiErr.IsTransient()).To(gomega.BeFalse())
	})

	t.Run("maps 403 for non-existent subscription to non-transient forbidden APIError", func(t *testing.T) {
		g := gomega.NewWithT(t)
		rt := stubRoundTripper(func(*http.Request) *http.Response {
			return jsonResponse(http.StatusForbidden, `{"error":"Forbidden"}`)
		})
		subscriber := pubsub.NewSubscriber(uuid.New(), uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		_, err := subscriber.Pull(context.Background())
		var apiErr *pubsub.APIError
		g.Expect(errors.As(err, &apiErr)).To(gomega.BeTrue())
		g.Expect(apiErr.StatusCode).To(gomega.Equal(http.StatusForbidden))
		g.Expect(apiErr.Msg).To(gomega.Equal("Forbidden"))
		g.Expect(apiErr.IsForbidden()).To(gomega.BeTrue())
		g.Expect(apiErr.IsTransient()).To(gomega.BeFalse())
	})

	t.Run("maps 413 on publish, ack, and nack to non-transient APIError", func(t *testing.T) {
		g := gomega.NewWithT(t)
		rt := stubRoundTripper(func(*http.Request) *http.Response {
			return jsonResponse(http.StatusRequestEntityTooLarge, `{"error":"Request Entity Too Large"}`)
		})
		topicID := uuid.New()
		publisher := pubsub.NewPublisher(topicID, pubsub.WithHTTPRoundTripper(rt))
		subscriber := pubsub.NewSubscriber(topicID, uuid.New(), pubsub.WithHTTPRoundTripper(rt))

		for _, err := range []error{
			publisher.Publish(context.Background(), [][]byte{payload}),
			subscriber.Ack(context.Background(), []string{"ack-1"}),
			subscriber.Nack(context.Background(), []string{"nack-1"}),
		} {
			var apiErr *pubsub.APIError
			g.Expect(errors.As(err, &apiErr)).To(gomega.BeTrue())
			g.Expect(apiErr.StatusCode).To(gomega.Equal(http.StatusRequestEntityTooLarge))
			g.Expect(apiErr.Msg).To(gomega.Equal("Request Entity Too Large"))
			g.Expect(apiErr.IsRequestEntityTooLarge()).To(gomega.BeTrue())
			g.Expect(apiErr.IsTransient()).To(gomega.BeFalse())
		}
	})

	t.Run("maps 408, 429, 500, and 503 to transient APIError", func(t *testing.T) {
		g := gomega.NewWithT(t)
		cases := []struct {
			status      int
			contentType string
			body        string
			expectedMsg string
			check       func(*pubsub.APIError) bool
		}{
			{
				status:      http.StatusRequestTimeout,
				contentType: "application/json",
				body:        `{"error":"Request Timeout"}`,
				expectedMsg: "Request Timeout",
				check:       nil,
			},
			{
				status:      http.StatusTooManyRequests,
				contentType: "text/plain",
				body:        "Too Many Requests",
				expectedMsg: "Too Many Requests",
				check:       (*pubsub.APIError).IsTooManyRequests,
			},
			{
				status:      http.StatusInternalServerError,
				contentType: "application/json",
				body:        `{"error":"Internal Server Error"}`,
				expectedMsg: "Internal Server Error",
				check:       (*pubsub.APIError).IsInternalServerError,
			},
			{
				status:      http.StatusServiceUnavailable,
				contentType: "application/json",
				body:        `{"error":"Service Unavailable"}`,
				expectedMsg: "Service Unavailable",
				check:       (*pubsub.APIError).IsServiceUnavailable,
			},
		}

		for _, tc := range cases {
			rt := stubRoundTripper(func(*http.Request) *http.Response {
				return &http.Response{
					StatusCode: tc.status,
					Header:     http.Header{"Content-Type": []string{tc.contentType}},
					Body:       io.NopCloser(bytes.NewBufferString(tc.body)),
				}
			})
			publisher := pubsub.NewPublisher(uuid.New(), pubsub.WithHTTPRoundTripper(rt))

			err := publisher.Purge(context.Background())
			var apiErr *pubsub.APIError
			g.Expect(errors.As(err, &apiErr)).To(gomega.BeTrue())
			g.Expect(apiErr.StatusCode).To(gomega.Equal(tc.status))
			g.Expect(apiErr.Msg).To(gomega.Equal(tc.expectedMsg))
			g.Expect(apiErr.IsTransient()).To(gomega.BeTrue())
			if tc.check != nil {
				g.Expect(tc.check(apiErr)).To(gomega.BeTrue())
			}
		}
	})

	t.Run("accepts 202 and 204 for Purge", func(t *testing.T) {
		g := gomega.NewWithT(t)
		for _, status := range []int{http.StatusAccepted, http.StatusNoContent} {
			rt := stubRoundTripper(func(*http.Request) *http.Response {
				return &http.Response{
					StatusCode: status,
					Header:     http.Header{},
					Body:       io.NopCloser(bytes.NewBuffer(nil)),
				}
			})
			publisher := pubsub.NewPublisher(uuid.New(), pubsub.WithHTTPRoundTripper(rt))
			g.Expect(publisher.Purge(context.Background())).To(gomega.Succeed())
		}
	})
}
