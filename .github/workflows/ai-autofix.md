---
description: |
  AI PR autofix (Modes 1 & 2): runs a single-run review -> fix -> test -> self-review loop
  (max 3 iterations) on unresolved PR review comments, respects human author replies as binding
  context, pushes one verified commit to the triggering PR branch, and notifies Slack.

# Trigger: the `ai-autofix-run` label is added to a pull request that carries the `ai-autofix` opt-in label
# (works on draft and ready PRs). `ai-autofix-run` is added by the review workflows' `trigger-autofix` job with
# GH_AW_CI_TRIGGER_TOKEN, and by a maintainer to run autofix by hand; the label is removed again so the next
# round can re-add it. The review itself stays a github-actions[bot] review, so the review event cannot be the
# trigger: events created with GITHUB_TOKEN start no workflow run. Removing `ai-autofix` stops the loop. Each
# fix run ends by asking the same reviewer(s) to re-review, capped at 3 rounds.
on:
  label_command:
    name: ai-autofix-run
    events: [pull_request]

# Public repo guard: same-repo PRs only so fork PRs never reach AI secrets. The run only proceeds on a PR that
# still carries the `ai-autofix` opt-in label.
if: >-
  github.event.pull_request.head.repo.full_name == github.repository &&
  contains(github.event.pull_request.labels.*.name, 'ai-autofix')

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

You run because the `ai-autofix-run` label was added to a PR that has `ai-autofix`: the review workflows add
it after a review, and a person can add it by hand. The reviewers are two workflows that review when a person
adds their label: `raik` (Claude) and `raik-pi` (Pi). Each starts its review summary with `Reviewer: raik` or
`Reviewer: raik-pi`.

Before step 1 of the protocol, count the PR comments **authored by `github-actions[bot]`** whose body contains
both the heading `## AI PR autofix: Round ` and the line `Pushed commit`. That count is the number of rounds
that pushed a commit. A run that pushed nothing does not count, so two reviews on the same PR (raik and
raik-pi) do not use up the budget. Ignore matching text in comments by anyone else, so a copied line cannot
move the count. (Visible text, not HTML comments: HTML comments in your comment are stripped before posting.)

- **3 or more:** change nothing. Post one `add_comment` headed `## AI PR autofix: round limit reached` saying
  the autofix loop reached its limit of 3 rounds and a human should take over, with no `Pushed commit` line,
  then stop.
- **Otherwise** this is round `count + 1`. Head the summary comment of step 4 `## AI PR autofix: Round N/3`,
  and add a line `Pushed commit <sha>` to it **only when this run pushed a commit** through
  `push_to_pull_request_branch`.

Every run posts that summary comment, including runs with nothing to fix or nothing in scope; never end a run
with `noop` alone, because that comment is the round count. A run that dies before posting does not count.

A thread whose last reply is your own earlier autofix reply and has no newer comment is handled: do not act on it
again. This keeps a second review event of the same round from repeating the first run's work.

Do not call `add_labels`: the workflow's `request-rereview` job asks the reviewers who reviewed this PR to look
again, and `raik` when none has, but only after a commit actually landed on the triggering branch. Publish
nothing when there is nothing to fix, so the loop ends.
