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
	"errors"
	"fmt"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/stackitcloud/pubsub-sdk-go/pkg/pubsub"
)

var _ = Describe("SDKError Interfaces", func() {
	Context("ConfigurationError", func() {
		ErrTestSentinel := pubsub.NewConfigurationError("test sentinel config error", nil)

		It("acts as a sentinel error", func() {
			err := ErrTestSentinel

			Expect(err.Error()).To(Equal("pubsub configuration error: test sentinel config error"))
			Expect(err.IsTransient()).To(BeFalse())
			Expect(err.Unwrap()).To(Succeed())

			Expect(errors.Is(err, ErrTestSentinel)).To(BeTrue())

			wrapped := fmt.Errorf("wrapper: %w", err)
			Expect(errors.Is(wrapped, ErrTestSentinel)).To(BeTrue())
			Expect(wrapped).To(MatchError(ErrTestSentinel))
		})

		It("correctly wraps and formats underlying errors", func() {
			rootCause := errors.New("missing credentials")
			err := pubsub.NewConfigurationError("init failed", rootCause)

			Expect(err.Error()).To(Equal("pubsub configuration error: init failed: missing credentials"))
			Expect(err.Unwrap()).To(Equal(rootCause))

			// Verify we can find the root cause via errors.Is
			Expect(errors.Is(err, rootCause)).To(BeTrue())
		})
	})

	Context("NetworkError", func() {
		It("wraps the error and is always transient", func() {
			rootCause := errors.New("dial tcp: i/o timeout")
			err := pubsub.NewNetworkError("failed to reach dataplane", rootCause)

			Expect(err.Error()).To(Equal("pubsub network error: failed to reach dataplane: dial tcp: i/o timeout"))
			Expect(err.IsTransient()).To(BeTrue(), "network errors should always be retryable")
			Expect(err.Unwrap()).To(Equal(rootCause))
			Expect(errors.Is(err, rootCause)).To(BeTrue())
		})

		It("wraps an underlying error using functional options and allows type extraction", func() {
			rootCause := errors.New("connection reset by peer")
			netErr := pubsub.NewNetworkError("dataplane unreachable", rootCause)

			// A StatusBadGateway is not triggered by a "connection reset by peer" error, but this is just a test
			apiErr := pubsub.NewAPIError(
				http.StatusBadGateway,
				[]byte(`{"error": "Bad Gateway"}`),
				pubsub.WithUnderlyingError(netErr),
			)

			Expect(errors.Is(apiErr, netErr)).To(BeTrue())
			Expect(errors.Is(apiErr, rootCause)).To(BeTrue())

			var extractedNetErr *pubsub.NetworkError
			Expect(errors.As(apiErr, &extractedNetErr)).To(BeTrue())

			Expect(extractedNetErr.Msg).To(Equal("dataplane unreachable"))
			Expect(extractedNetErr.IsTransient()).To(BeTrue())
		})
	})

	Context("APIError", func() {
		It("parses standard dataplane JSON error responses", func() {
			body := []byte(`{"error": "Forbidden"}`)
			err := pubsub.NewAPIError(http.StatusForbidden, body)

			// Format and properties
			Expect(err.Error()).To(Equal("pubsub api error (status: 403): Forbidden"))
			Expect(err.Msg).To(Equal("Forbidden"))

			// Status checkers
			Expect(err.IsForbidden()).To(BeTrue())
			Expect(err.IsTransient()).To(BeFalse(), "403 is not transient")
		})

		It("identifies transient timeout, rate limit, and server errors", func() {
			err408 := pubsub.NewAPIError(http.StatusRequestTimeout, []byte(`{"error": "Request Timeout"}`))
			Expect(err408.IsTransient()).To(BeTrue(), "408 should be transient")

			err429 := pubsub.NewAPIError(http.StatusTooManyRequests, []byte("Too Many Requests"))
			Expect(err429.IsTooManyRequests()).To(BeTrue())
			Expect(err429.Msg).To(Equal("Too Many Requests"))
			Expect(err429.IsTransient()).To(BeTrue(), "429 should be transient")

			err500 := pubsub.NewAPIError(http.StatusInternalServerError, []byte(`{"error": "Internal Server Error"}`))
			Expect(err500.IsInternalServerError()).To(BeTrue())
			Expect(err500.IsTransient()).To(BeTrue(), "500 should be transient")

			err503 := pubsub.NewAPIError(http.StatusServiceUnavailable, []byte(`{"error": "Service Unavailable"}`))
			Expect(err503.IsServiceUnavailable()).To(BeTrue())
			Expect(err503.IsTransient()).To(BeTrue(), "503 should be transient")
		})

		It("falls back cleanly on malformed JSON or plain text", func() {
			body := []byte("gateway timeout html or plain text")
			err := pubsub.NewAPIError(http.StatusGatewayTimeout, body)

			Expect(err.Msg).To(Equal("gateway timeout html or plain text"))
			Expect(err.IsTransient()).To(BeTrue()) // 504 is >= 500
		})

		It("falls back if JSON is valid but missing the error field", func() {
			body := []byte(`{"unrelated_field": "foo"}`)
			err := pubsub.NewAPIError(http.StatusBadRequest, body)

			Expect(err.Msg).To(Equal(`{"unrelated_field": "foo"}`))
			Expect(err.IsBadRequest()).To(BeTrue())
		})

		It("handles completely empty response bodies", func() {
			err := pubsub.NewAPIError(http.StatusInternalServerError, []byte{})

			Expect(err.Msg).To(Equal("api request failed with no response body"))
		})

		It("identifies non-transient client errors (400, 401, 403, 413)", func() {
			err400 := pubsub.NewAPIError(http.StatusBadRequest, []byte(`{"error": "Bad Request"}`))
			Expect(err400.IsBadRequest()).To(BeTrue())
			Expect(err400.IsTransient()).To(BeFalse(), "400 is not transient")

			err401 := pubsub.NewAPIError(http.StatusUnauthorized, []byte(`{"error": "Unauthorized"}`))
			Expect(err401.IsUnauthorized()).To(BeTrue())
			Expect(err401.IsTransient()).To(BeFalse(), "401 is not transient")

			err403 := pubsub.NewAPIError(http.StatusForbidden, []byte(`{"error": "Forbidden"}`))
			Expect(err403.IsForbidden()).To(BeTrue())
			Expect(err403.IsTransient()).To(BeFalse(), "403 is not transient")

			err413 := pubsub.NewAPIError(http.StatusRequestEntityTooLarge, []byte(`{"error": "Request Entity Too Large"}`))
			Expect(err413.IsRequestEntityTooLarge()).To(BeTrue())
			Expect(err413.IsTransient()).To(BeFalse(), "413 is not transient")
		})

		It("correctly unwraps an underlying error", func() {
			rootCause := errors.New("custom wrapped error")
			err := pubsub.NewAPIError(
				http.StatusInternalServerError,
				[]byte(`{"error": "Internal Server Error"}`),
				pubsub.WithUnderlyingError(rootCause),
			)

			Expect(err.Unwrap()).To(Equal(rootCause))
			Expect(errors.Is(err, rootCause)).To(BeTrue())
		})
	})
})
