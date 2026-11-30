#!/usr/bin/env bash
# Copyright 2026 Schwarz Digits Cloud GmbH & Co. KG
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -e

: "${PROJECT_ID:?Environment variable PROJECT_ID is required}"
REGION="${REGION:-eu01}"
BASE_URL="${BASE_URL:-https://pubsub.api.qa.stackit.cloud/v1alpha}"

if [ -z "${PUBLISHER_MAIL:-}" ] && [ -n "${STACKIT_SERVICE_ACCOUNT_KEY:-}" ]; then
  PUBLISHER_MAIL=$(echo "$STACKIT_SERVICE_ACCOUNT_KEY" | jq -r '.credentials.iss // empty')
fi
: "${PUBLISHER_MAIL:?Environment variable PUBLISHER_MAIL must be set or derivable from STACKIT_SERVICE_ACCOUNT_KEY}"

# Get token from stackit cli
TOKEN=$(stackit auth get-access-token)

#TOPIC
echo "Creating Topic via curl (Targeting: $REGION)..."
TOPICRESPONSE=$(curl -s -w "\n%{http_code}" -X POST "${BASE_URL}/projects/${PROJECT_ID}/regions/${REGION}/topics" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"displayName\": \"ci-topic-$(date +%s)\"}")

HTTP_STATUS=$(echo "$TOPICRESPONSE" | tail -n 1)
TOPICBODY=$(echo "$TOPICRESPONSE" | sed '$d')
echo "Response Body: $TOPICBODY"

if [ "$HTTP_STATUS" -ne 202 ]; then
  echo "::error file=scripts/create-pubsub-resources.sh::Failed to create topic (HTTP $HTTP_STATUS) - Response: $TOPICBODY"
  exit 1
fi

TOPIC_ID=$(echo "$TOPICBODY" | jq -r '.id // empty')
: "${TOPIC_ID:?Failed to parse topic ID from response: $TOPICBODY}"
echo "Success! Topic ID: $TOPIC_ID"
if [ -n "${GITHUB_ENV:-}" ]; then
  echo "TOPIC_ID=$TOPIC_ID" >> "$GITHUB_ENV"
fi

echo "Waiting for topic to become active..."
for i in {1..50}; do
  STATUS=$(curl -s -H "Authorization: Bearer ${TOKEN}" "${BASE_URL}/projects/${PROJECT_ID}/regions/${REGION}/topics/${TOPIC_ID}" | jq -r '.state')
  echo "Current topic status: $STATUS"
  if [ "$STATUS" == "active" ]; then
    break
  fi
  if [ "$i" -eq 50 ]; then
    echo "::error file=scripts/create-pubsub-resources.sh::Topic $TOPIC_ID did not become active in time."
    exit 1
  fi
  sleep 5
done

#SUBSCRIPTION
echo "Creating Subscription via curl (Targeting: $REGION)..."
SUBRESPONSE=$(curl -s -w "\n%{http_code}" -X POST "${BASE_URL}/projects/${PROJECT_ID}/regions/${REGION}/topics/${TOPIC_ID}/subscriptions" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"displayName\": \"ci-sub-$(date +%s)\"}")

HTTP_STATUS=$(echo "$SUBRESPONSE" | tail -n 1)
SUBBODY=$(echo "$SUBRESPONSE" | sed '$d')
echo "Response Body: $SUBBODY"

if [ "$HTTP_STATUS" -ne 202 ]; then
  echo "::error file=scripts/create-pubsub-resources.sh::Failed to create subscription (HTTP $HTTP_STATUS) - Response: $SUBBODY"
  exit 1
fi

SUBSCRIPTION_ID=$(echo "$SUBBODY" | jq -r '.id // empty')
: "${SUBSCRIPTION_ID:?Failed to parse subscription ID from response: $SUBBODY}"
echo "Success! Subscription ID: $SUBSCRIPTION_ID"
if [ -n "${GITHUB_ENV:-}" ]; then
  echo "SUBSCRIPTION_ID=$SUBSCRIPTION_ID" >> "$GITHUB_ENV"
fi

echo "Waiting for subscription to become active..."
for i in {1..50}; do
  STATUS=$(curl -s -H "Authorization: Bearer ${TOKEN}" "${BASE_URL}/projects/${PROJECT_ID}/regions/${REGION}/topics/${TOPIC_ID}/subscriptions/${SUBSCRIPTION_ID}" | jq -r '.state')
  echo "Current subscription status: $STATUS"
  if [ "$STATUS" == "active" ]; then
    break
  fi
  if [ "$i" -eq 50 ]; then
    echo "::error file=scripts/create-pubsub-resources.sh::Subscription $SUBSCRIPTION_ID did not become active in time."
    exit 1
  fi
  sleep 5
done


#ACCESS
echo "Granting Publisher Access via curl (Targeting: $REGION)..."
PUBLISHER_RESPONSE=$(curl -s -w "\n%{http_code}" -X PATCH "${BASE_URL}/projects/${PROJECT_ID}/regions/${REGION}/topics/${TOPIC_ID}/publishers" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"emailAddress\": \"$PUBLISHER_MAIL\"}")

HTTP_STATUS=$(echo "$PUBLISHER_RESPONSE" | tail -n 1)
PUBLISHER_BODY=$(echo "$PUBLISHER_RESPONSE" | sed '$d')

if [ "$HTTP_STATUS" -ne 202 ]; then
  echo "::error file=scripts/create-pubsub-resources.sh::Failed to grant publisher access (HTTP $HTTP_STATUS) - Response: $PUBLISHER_BODY"
  exit 1
fi

echo "Granting Subscriber Access via curl (Targeting: $REGION)..."
SUBSCRIBER_RESPONSE=$(curl -s -w "\n%{http_code}" -X PATCH "${BASE_URL}/projects/${PROJECT_ID}/regions/${REGION}/topics/${TOPIC_ID}/subscriptions/${SUBSCRIPTION_ID}/subscribers" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"emailAddress\": \"$PUBLISHER_MAIL\"}")

HTTP_STATUS=$(echo "$SUBSCRIBER_RESPONSE" | tail -n 1)
SUBSCRIBER_BODY=$(echo "$SUBSCRIBER_RESPONSE" | sed '$d')

if [ "$HTTP_STATUS" -ne 202 ]; then
  echo "::error file=scripts/create-pubsub-resources.sh::Failed to grant subscriber access (HTTP $HTTP_STATUS) - Response: $SUBSCRIBER_BODY"
  exit 1
fi

echo "Waiting for access permissions to propagate..."
sleep 5
