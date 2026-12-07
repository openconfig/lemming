#!/bin/bash
# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Tags every lemming image in Artifact Registry except the current ga image
# with deprecated-public-image-<digest>, so superseded public images carry a
# deprecation lifecycle tag. Images that already have a *public-image-* tag
# are left alone, which makes the script safe to rerun.
#
# Usage: PROJECT_ID=<project> [DRY_RUN=true] cloudbuild/deprecate-old-lemming-images.sh

set -euo pipefail

PROJECT_ID="${PROJECT_ID:?PROJECT_ID must be set}"
LOCATION="${LOCATION:-us-west1}"
REPOSITORY="${REPOSITORY:-release}"
PACKAGE="${PACKAGE:-lemming}"
GA_TAG="${GA_TAG:-ga}"
DRY_RUN="${DRY_RUN:-false}"

image="${LOCATION}-docker.pkg.dev/${PROJECT_ID}/${REPOSITORY}/${PACKAGE}"

# One line per digest: "<sha256:digest>\t<tag1>,<tag2>,...".
listing="$(gcloud artifacts docker images list "${image}" \
	--include-tags --format='value(version,tags)')"

ga_digest=""
while IFS=$'\t' read -r digest tags; do
	if [[ -n "${digest}" && ",${tags}," == *",${GA_TAG},"* ]]; then
		ga_digest="${digest}"
	fi
done <<<"${listing}"

if [[ -z "${ga_digest}" ]]; then
	echo "No image tagged ${GA_TAG} in ${image}; not deprecating anything." >&2
	exit 1
fi
echo "Keeping ${image}:${GA_TAG} (${ga_digest})."

count=0
while IFS=$'\t' read -r digest tags; do
	if [[ -z "${digest}" || "${digest}" == "${ga_digest}" ]]; then
		continue
	fi
	if [[ "${tags}" == *public-image-* ]]; then
		continue
	fi
	tag="deprecated-public-image-${digest#sha256:}"
	count=$((count + 1))
	if [[ "${DRY_RUN}" == "true" ]]; then
		echo "DRY_RUN: would tag ${digest} as ${tag}."
		continue
	fi
	if ! out="$(gcloud artifacts tags create "${tag}" \
		--location="${LOCATION}" --repository="${REPOSITORY}" \
		--package="${PACKAGE}" --version="${digest}" \
		--project="${PROJECT_ID}" --quiet 2>&1)"; then
		if [[ "${out}" == *ALREADY_EXISTS* ]]; then
			echo "${digest} already has ${tag}."
			continue
		fi
		echo "${out}" >&2
		exit 1
	fi
	echo "Tagged ${digest} as ${tag}."
done <<<"${listing}"

echo "Found ${count} superseded image(s) without a lifecycle tag."
