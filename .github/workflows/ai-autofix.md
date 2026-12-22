---
description: |
  AI PR autofix (Modes 1 & 2): runs a single-run review -> fix -> test -> self-review loop
  (max 3 iterations) on unresolved PR review comments, respects human author replies as binding
  context, pushes one verified commit to the triggering PR branch, and notifies Slack.

# Trigger: a maintainer adds the `ai-autofix` label to a pull request (works on draft and ready PRs).
# label_command removes the label so re-adding it triggers another run.
on:
  label_command:
    name: ai-autofix
    events: [pull_request]

# Public repo guard: same-repo PRs only so fork PRs never reach AI secrets.
if: ${{ github.event.pull_request.head.repo.full_name == github.repository }}

permissions:
  contents: read
  pull-requests: read

timeout-minutes: 45

max-ai-credits: 250

concurrency:
  job-discriminator: ${{ github.run_id }}

imports:
  - shared/ai-autofix-prompt.md

engine:
  id: claude

tools:
  edit:
  bash: true
  github:
    toolsets: [context, repos, pull_requests]

network: defaults

safe-outputs:
  push-to-pull-request-branch:
    target: triggering
    max: 1
    if-no-changes: ignore
    protected-files: request-review
    # Hard backstop for the canonical protectedPaths list in devsurface-ai
    # skills/address-pr-review/references/factory-contract.yaml: stripped from the patch before any
    # push, including paths gh-aw's built-in set does not know (Cargo.toml, generic *.lock /
    # *.lock.json, requirements variants). The prompt marks such threads `ask`.
    excluded-files:
      - ".github/**"
      - ".agents/**"
      - ".claude/**"
      - "**/AGENTS.md"
      - "**/CLAUDE.md"
      - "**/go.mod"
      - "**/go.sum"
      - "**/package.json"
      - "**/package-lock.json"
      - "**/pnpm-lock.yaml"
      - "**/pyproject.toml"
      - "**/*requirements*.txt"
      - "**/requirements*.in"
      - "**/Cargo.toml"
      - "**/*.lock"
      - "**/*.lock.json"
    fallback-as-pull-request: true
  reply-to-pull-request-review-comment:
    max: 25
  add-comment:
    max: 1
  create-issue: false
  report-failure-as-issue: false
  report-failed-jobs: false
  threat-detection:
    report-as-issue: false
  noop:
    report-as-issue: false
  report-incomplete:
    create-issue: false
  report-missing-tool:
    create-issue: false
  report-missing-data:
    create-issue: false

jobs:
  notify-slack:
    needs: [safe_outputs]
    if: ${{ always() && needs.safe_outputs.result == 'success' && vars.AI_SLACK_CHANNEL != '' }}
    runs-on: ubuntu-latest
    permissions:
      contents: read
      pull-requests: read
    steps:
      - name: Post autofix notification to Slack
        env:
          SLACK_TOKEN: ${{ secrets.SLACK_BOT_TOKEN }}
          SLACK_CHANNEL: ${{ vars.AI_SLACK_CHANNEL }}
          PR_NUMBER: ${{ github.event.pull_request.number }}
          PR_URL: ${{ github.server_url }}/${{ github.repository }}/pull/${{ github.event.pull_request.number }}
          RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}
        run: |
          if [[ -z "${SLACK_TOKEN}" ]]; then
            echo "SLACK_BOT_TOKEN is not configured; skipping Slack notification."
            exit 0
          fi
          text=":wrench: AI autofix finished on <${PR_URL}|${GITHUB_REPOSITORY}#${PR_NUMBER}> (<${RUN_URL}|Run>)"
          curl -sS --fail-with-body https://slack.com/api/chat.postMessage \
            -H "Authorization: Bearer ${SLACK_TOKEN}" \
            -H 'Content-Type: application/json; charset=utf-8' \
            -d "$(jq -n --arg c "${SLACK_CHANNEL}" --arg t "${text}" '{channel: $c, text: $t}')" \
            | jq -e '.ok' >/dev/null
---

# AI PR autofix

Address unresolved review comments on pull request #${{ github.event.pull_request.number }} in
`${{ github.repository }}` (head SHA `${{ github.event.pull_request.head.sha }}`, base SHA
`${{ github.event.pull_request.base.sha }}`).

Delivery mode: **push one verified commit directly to the triggering PR branch** via
`push_to_pull_request_branch`.
