---
description: |
  AI PR suggest-fixes (Mode 3): runs a single-run review -> fix -> test -> self-review loop
  (max 3 iterations) on unresolved PR review comments, respects human author replies as binding
  context, opens a draft sub-PR targeting the original PR's head branch, and notifies Slack.

# Trigger: a maintainer adds the `ai-suggest-pr` label to a pull request (works on draft and ready PRs).
# Statically separated from ai-autofix.md so this workflow cannot push directly to the author's branch.
on:
  label_command:
    name: ai-suggest-pr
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
  create-pull-request:
    draft: true
    allowed-base-branches: ["*"]
    stacked: true
    title-prefix: "[ai-autofix] "
    max: 1
    if-no-changes: ignore
    auto-close-issue: false
    fallback-as-issue: false
    protected-files: request-review
    # Same canonical protectedPaths backstop as ai-autofix.md: stripped from the patch before the
    # draft sub-PR is created. The prompt marks such threads `ask`.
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
  # Status-only notification: runs even when detection flags or fails (see gh-aw custom-job detection gates).
  notify-slack:
    needs: [agent, detection, safe_outputs]
    detection-gate: status-only
    if: ${{ always() && needs.safe_outputs.result == 'success' && vars.AI_SLACK_CHANNEL != '' }}
    runs-on: ubuntu-latest
    permissions:
      contents: read
      pull-requests: read
    steps:
      - name: Post suggest-PR notification to Slack
        env:
          SLACK_TOKEN: ${{ secrets.SLACK_BOT_TOKEN }}
          SLACK_CHANNEL: ${{ vars.AI_SLACK_CHANNEL }}
          PR_NUMBER: ${{ github.event.pull_request.number }}
          PR_URL: ${{ github.server_url }}/${{ github.repository }}/pull/${{ github.event.pull_request.number }}
          SUB_PR_URL: ${{ needs.safe_outputs.outputs.created_pr_url }}
          RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}
        run: |
          if [[ -z "${SLACK_TOKEN}" ]]; then
            echo "SLACK_BOT_TOKEN is not configured; skipping Slack notification."
            exit 0
          fi
          if [[ -n "${SUB_PR_URL}" ]]; then
            text=":twisted_rightwards_arrows: AI suggest-PR opened <${SUB_PR_URL}|draft sub-PR> for <${PR_URL}|${GITHUB_REPOSITORY}#${PR_NUMBER}> (<${RUN_URL}|Run>)"
          else
            text=":twisted_rightwards_arrows: AI suggest-PR finished on <${PR_URL}|${GITHUB_REPOSITORY}#${PR_NUMBER}> with no code changes (<${RUN_URL}|Run>)"
          fi
          curl -sS --fail-with-body https://slack.com/api/chat.postMessage \
            -H "Authorization: Bearer ${SLACK_TOKEN}" \
            -H 'Content-Type: application/json; charset=utf-8' \
            -d "$(jq -n --arg c "${SLACK_CHANNEL}" --arg t "${text}" '{channel: $c, text: $t}')" \
            | jq -e '.ok' >/dev/null
---

# AI PR suggest-fixes (draft sub-PR)

Address unresolved review comments on pull request #${{ github.event.pull_request.number }} in
`${{ github.repository }}` (head SHA `${{ github.event.pull_request.head.sha }}`, base SHA
`${{ github.event.pull_request.base.sha }}`).

Delivery mode: **open a draft sub-PR targeting the triggering PR's head branch** via
`create_pull_request` (pass the triggering PR's `head.ref` as the base branch, never `main`)
so the PR author can inspect or cherry-pick the proposed fixes before merging them into their PR
branch. Do not push directly to the triggering PR's branch.
