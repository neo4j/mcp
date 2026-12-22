---
description: |
  AI PR autofix (Modes 1 & 2): runs a single-run review -> fix -> test -> self-review loop
  (max 3 iterations) on unresolved PR review comments, respects human author replies as binding
  context, pushes one verified commit to the triggering PR branch, and notifies Slack.

# Trigger 1: a maintainer adds the `ai-autofix` label to a pull request (works on draft and ready PRs).
# The label stays on the PR as the opt-in for the review -> fix loop; removing it stops the loop.
# Trigger 2: a COMMENT review whose body carries `Reviewer: raik` or `Reviewer: raik-pi`, submitted by the
# AI reviewer account (the `AI_REVIEW_BOT_LOGIN` repo variable — the owner of `GH_AW_CI_TRIGGER_TOKEN`) or by
# github-actions[bot], on a PR that carries `ai-autofix`. Each fix run ends by asking the same reviewer(s) to
# re-review, capped at 3 rounds.
on:
  label_command:
    name: ai-autofix
    events: [pull_request]
    remove_label: false
  pull_request_review:
    types: [submitted]

# Public repo guard: same-repo PRs only so fork PRs never reach AI secrets. Review events only count when
# the reviewer marker is present and the reviewer is the AI reviewer account, so no other review workflow or
# outsider review starts a run. `author_association` is not used: in the event payload it is the public value
# (CONTRIBUTOR), even for a repo member.
if: >-
  github.event.pull_request.head.repo.full_name == github.repository &&
  (github.event_name != 'pull_request_review' ||
  ((github.event.review.user.login == 'github-actions[bot]' ||
  (vars.AI_REVIEW_BOT_LOGIN != '' && github.event.review.user.login == vars.AI_REVIEW_BOT_LOGIN)) &&
  github.event.review.state == 'commented' &&
  contains(github.event.review.body, 'Reviewer: raik') &&
  contains(github.event.pull_request.labels.*.name, 'ai-autofix')))

permissions:
  contents: read
  pull-requests: read

timeout-minutes: 45

max-ai-credits: 250

# One run per PR at a time. GitHub keeps one running and one pending run per group and cancels older pending
# ones, so with a label event plus two review events the last trigger wins. Dropping the intermediate trigger
# is fine: the surviving run sees the earlier run's replies.
concurrency:
  group: ai-autofix-${{ github.event.pull_request.number }}
  cancel-in-progress: false

imports:
  - shared/ai-autofix-prompt.md

engine:
  id: claude

tools:
  edit:
  bash: true
  github:
    toolsets: [context, repos, pull_requests]

network:
  allowed: [defaults, go]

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
  # Asks the reviewers who reviewed this PR to look again, and `raik` when none has reviewed it yet. Runs only
  # when the commit landed on the triggering branch: a fallback PR or a patch stripped by `excluded-files` leaves
  # push_commit_sha empty, so the reviewers are not asked to re-review unchanged code. The label token is needed
  # because events made with GITHUB_TOKEN start no workflows.
  request-rereview:
    needs: [detection, safe_outputs]
    if: >-
      needs.safe_outputs.outputs.push_commit_sha != '' &&
      needs.safe_outputs.outputs.code_push_failure_count == '0'
    runs-on: ubuntu-latest
    permissions:
      contents: read
      pull-requests: write
    steps:
      - name: Re-request review from the AI reviewers
        env:
          GH_TOKEN: ${{ secrets.GH_AW_CI_TRIGGER_TOKEN }}
          REPO: ${{ github.repository }}
          PR_NUMBER: ${{ github.event.pull_request.number }}
          REVIEW_BOT: ${{ vars.AI_REVIEW_BOT_LOGIN }}
        run: |
          set -euo pipefail
          reviews=$(gh api "repos/$REPO/pulls/$PR_NUMBER/reviews" --paginate \
            --jq '.[] | "\(.user.login)\t\((.body // "") | gsub("\n"; " "))"' \
            | awk -F'\t' -v bot="$REVIEW_BOT" '$1 == "github-actions[bot]" || (bot != "" && $1 == bot) { print $2 }')
          labels=()
          grep -qE 'Reviewer: raik([^-]|$)' <<<"$reviews" && labels+=(raik) || true
          grep -qF 'Reviewer: raik-pi' <<<"$reviews" && labels+=(raik-pi) || true
          if [ "${#labels[@]}" -eq 0 ]; then labels=(raik); fi
          for label in "${labels[@]}"; do
            gh api -X POST "repos/$REPO/issues/$PR_NUMBER/labels" -f "labels[]=$label"
          done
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

## Review loop (this workflow only)

You run either because a person added `ai-autofix`, or because a reviewer submitted a review on a PR that has
`ai-autofix`. The reviewers are two workflows that review when a person adds their label: `raik` (Claude) and
`raik-pi` (Pi). Each starts its review summary with `Reviewer: raik` or `Reviewer: raik-pi`.

Before step 1 of the protocol, count the PR comments **authored by `github-actions[bot]`** that contain the
marker `<!-- ai-autofix-round -->`. That count is the number of rounds already run. Ignore the marker in
comments by anyone else, so a copied marker cannot move the count.

- **3 or more:** change nothing. Post one `add_comment` saying the autofix loop reached its limit of 3 rounds
  and a human should take over (include the marker), then stop.
- **Otherwise** this is round `count + 1`. Include `<!-- ai-autofix-round -->` and `Round N/3` in the summary
  comment of step 4.

Every run posts that summary comment, including runs with nothing to fix or nothing in scope; never end a run
with `noop` alone, because the marker is the round count. A run that dies before posting does not count.

A thread whose last reply is your own earlier autofix reply and has no newer comment is handled: do not act on it
again. This keeps a second review event of the same round from repeating the first run's work.

Do not call `add_labels`: the workflow's `request-rereview` job asks the reviewers who reviewed this PR to look
again, and `raik` when none has, but only after a commit actually landed on the triggering branch. Publish
nothing when there is nothing to fix, so the loop ends.
