---
description: |
  AI PR review (Pi on Fireworks): runs the same review prompt as ai-review.md on an open-weights
  Fireworks model so the team can compare Claude and Pi reviews on the same pull request, then
  notifies Slack.

# Trigger: a maintainer adds the `raik-pi` label to a pull request (works on draft and ready PRs).
# label_command removes the label so re-adding it requests another review.
on:
  label_command:
    name: raik-pi
    events: [pull_request]

# Public repo guard: same-repo PRs only so fork PRs never reach AI secrets.
if: ${{ github.event.pull_request.head.repo.full_name == github.repository }}

permissions:
  contents: read
  pull-requests: read
  id-token: write

timeout-minutes: 30

max-ai-credits: 250

concurrency:
  job-discriminator: ${{ github.run_id }}

imports:
  - shared/ai-review-prompt.md

# Fireworks serves an OpenAI-compatible API, so Pi talks to it as `openai`.
# The first slash of `model` names the provider and the rest is the exact upstream model ID.
engine:
  id: pi
  model: fireworks/accounts/fireworks/models/glm-5p3
  model-provider: openai
  model-catalog: false
  env:
    OPENAI_BASE_URL: https://api.fireworks.ai/inference/v1
    CODEX_API_KEY: ${{ secrets.FIREWORKS_API_KEY }}
    OPENAI_API_KEY: ${{ secrets.FIREWORKS_API_KEY }}

network:
  allowed:
    - defaults
    - api.fireworks.ai

tools:
  github:
    toolsets: [context, repos, pull_requests]

safe-outputs:
  create-pull-request-review-comment:
    max: 15
  submit-pull-request-review:
    max: 1
    allowed-events: [COMMENT]
  create-issue: false
  report-failure-as-issue: false
  report-failed-jobs: false
  threat-detection:
    report-as-issue: false
    engine:
      id: claude
      model: detection
      auth:
        type: github-oidc
        provider: anthropic
        federation-rule-id: ${{ vars.AI_REVIEW_ANTHROPIC_FEDERATION_RULE_ID }}
        organization-id: ${{ vars.ANTHROPIC_ORGANIZATION_ID }}
        service-account-id: ${{ vars.AI_REVIEW_ANTHROPIC_SERVICE_ACCOUNT_ID }}
        workspace-id: ${{ vars.OMNI_PLATFORM_ANTHROPIC_WORKSPACE_ID }}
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
      - name: Post review notification to Slack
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
          text=":mag: AI review (Pi / Fireworks / raik-pi) finished on <${PR_URL}|${GITHUB_REPOSITORY}#${PR_NUMBER}> (<${RUN_URL}|Run>)"
          curl -sS --fail-with-body https://slack.com/api/chat.postMessage \
            -H "Authorization: Bearer ${SLACK_TOKEN}" \
            -H 'Content-Type: application/json; charset=utf-8' \
            -d "$(jq -n --arg c "${SLACK_CHANNEL}" --arg t "${text}" '{channel: $c, text: $t}')" \
            | jq -e '.ok' >/dev/null
---

# AI PR review (Pi, Fireworks)

Review pull request #${{ github.event.pull_request.number }} in `${{ github.repository }}`.

Start the summary of the `submit_pull_request_review` call with the line `Reviewer: raik-pi`.
