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
	"context"
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/stackitcloud/pubsub-sdk-go/pkg/pubsub"
)

var _ = Describe("publish a message", func() {
	Context("publish a message", func() {
		It("should publish the message and return a message ID", func(ctx context.Context) {
			publisher := pubsub.NewPublisher(topicId, pubsub.WithHTTPRoundTripper(rt), pubsub.WithHost(environment))

			err := publisher.PublishStrings(ctx, "Hello, Stackit!")

			Expect(err).ToNot(HaveOccurred())
		})

		It("should return a 400 APIError when publishing too many messages", func(ctx context.Context) {
			publisher := pubsub.NewPublisher(topicId, pubsub.WithHTTPRoundTripper(rt), pubsub.WithHost(environment))

			messages := make([][]byte, 33)
			for i := range messages {
				messages[i] = []byte("message")
			}

			err := publisher.Publish(ctx, messages)
			var apiErr *pubsub.APIError
			Expect(errors.As(err, &apiErr)).To(BeTrue())
			Expect(apiErr.IsBadRequest()).To(BeTrue())
			Expect(apiErr.IsTransient()).To(BeFalse())
			Expect(apiErr.Error()).To(ContainSubstring("Too many messages"))
		})
	})

	Context("Purging a topic", func() {
		It("should successfully remove all messages from the topic", func(ctx context.Context) {
			publisher := pubsub.NewPublisher(topicId, pubsub.WithHTTPRoundTripper(rt), pubsub.WithHost(environment))
			subscriber := pubsub.NewSubscriber(topicId, subscriptionId, pubsub.WithHTTPRoundTripper(rt), pubsub.WithHost(environment))

			err := publisher.PublishStrings(ctx, "message-to-be-purged-1", "message-to-be-purged-2")
			Expect(err).ToNot(HaveOccurred())

			Eventually(func(g Gomega) {
				msgsBefore, err := subscriber.Pull(ctx, pubsub.WithMaxMessages(10))
				g.Expect(err).ToNot(HaveOccurred())
				g.Expect(msgsBefore).ToNot(BeEmpty(), "Topic should have messages before purge")
				// nack so the messages stay visible for the purge check instead of until the ack deadline
				g.Expect(subscriber.Nack(ctx, msgsBefore.AckIDs())).To(Succeed())
			}).WithTimeout(5 * time.Second).WithPolling(500 * time.Millisecond).Should(Succeed())

			err = publisher.Purge(ctx)
			Expect(err).ToNot(HaveOccurred())

			Eventually(func(g Gomega) {
				msgsAfter, err := subscriber.Pull(ctx, pubsub.WithMaxMessages(10))
				g.Expect(err).ToNot(HaveOccurred())
				if len(msgsAfter) > 0 {
					g.Expect(subscriber.Nack(ctx, msgsAfter.AckIDs())).To(Succeed())
				}
				g.Expect(msgsAfter).To(BeEmpty(), "Topic should be empty after purge")
			}).WithTimeout(5 * time.Second).WithPolling(500 * time.Millisecond).Should(Succeed())
		})
	})
})
