#!/usr/bin/env bash
# Run from the trusted base checkout. Read the PR's .env as data, never as shell code.
set -euo pipefail

if [[ ! "${PR_HEAD_SHA:-}" =~ ^[0-9a-f]{40}$ ]]; then
    echo "PR_HEAD_SHA must be a full commit SHA" >&2
    exit 1
fi
: "${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}"

printf 'Resolving Quay image from %s@%s\n' "$GITHUB_REPOSITORY" "$PR_HEAD_SHA" >&2
pr_env=$(gh api --header 'Accept: application/vnd.github.raw+json' \
    "repos/${GITHUB_REPOSITORY}/contents/.env?ref=${PR_HEAD_SHA}")

# Reject missing or duplicate keys instead of silently falling back to the base image.
if ! image=$(printf '%s\n' "$pr_env" | awk -F= '
    $1 == "QUAY_IMAGE" {
        count++
        image = substr($0, index($0, "=") + 1)
        sub(/\r$/, "", image)
    }
    END {
        if (count != 1) exit 1
        print image
    }
'); then
    echo "PR .env must contain exactly one QUAY_IMAGE entry" >&2
    exit 1
fi

# Only allow versioned Quay release tags from the expected Red Hat repository.
# In particular, do not let PR data become shell syntax, Docker options, or env-file entries.
if [[ ! "$image" =~ ^registry\.redhat\.io/quay/quay-rhel8:v[0-9]+\.[0-9]+\.[0-9]+(-[0-9]+)?$ ]]; then
    echo "QUAY_IMAGE must use registry.redhat.io/quay/quay-rhel8:v<major>.<minor>.<patch>[-<build>]" >&2
    exit 1
fi

printf '%s\n' "$image"
