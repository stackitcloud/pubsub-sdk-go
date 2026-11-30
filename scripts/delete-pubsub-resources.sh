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

# Configuration
: "${PROJECT_ID:?Environment variable PROJECT_ID is required}"
REGION="${REGION:-eu01}"
BASE_URL="${BASE_URL:-https://pubsub.api.qa.stackit.cloud/v1alpha}"

if [ -z "$TOPIC_ID" ]; then
    echo "No TOPIC_ID found, skipping cleanup."
    exit 0
fi

# Get token from stackit cli
TOKEN=$(stackit auth get-access-token)

# We use force=true query parameter on the topic deletion to perform a cascading delete of the topic
# and all of its active subscriptions.
echo "Cleaning up Topic: $TOPIC_ID with force=true"
DELETE_RESPONSE=$(curl -s -w "\n%{http_code}" -X DELETE \
  -H "Authorization: Bearer ${TOKEN}" \
  --url "${BASE_URL}/projects/${PROJECT_ID}/regions/${REGION}/topics/${TOPIC_ID}?force=true")

HTTP_STATUS=$(echo "$DELETE_RESPONSE" | tail -n 1)
DELETE_BODY=$(echo "$DELETE_RESPONSE" | sed '$d')

if [ "$HTTP_STATUS" -ne 202 ]; then
  echo "::warning file=scripts/delete-pubsub-resources.sh::Failed to delete topic $TOPIC_ID (HTTP $HTTP_STATUS) - Response: $DELETE_BODY"
else
  echo "Successfully deleted topic $TOPIC_ID (HTTP $HTTP_STATUS)"
fi
