# Issue tracker: GitHub

Specifications, tickets and triage state for this repository live in GitHub Issues.
Use the `gh` CLI from the repository root.

## Conventions

- Create: `gh issue create --title "..." --body-file -`
- Read: `gh issue view <number> --json number,title,body,labels,comments`
- List open work: `gh issue list --state open --limit 100 --json number,title,labels,url`
- Parent specification: create a specification as a sub-issue of the relevant direction issue with `--parent`.
- Child ticket: create each ticket as a sub-issue of its specification.
- Blocking edge: use `--blocked-by` with the issue number. Native dependencies are the
  authoritative gate; a `Blocked by` body line is only a fallback when the API rejects
  a native edge.
- Frontier: choose an open, unassigned ticket whose native blocking count is zero.
- Claim: assign the ticket to the working account before starting.
- Resolve: add a result comment, close the ticket, then update the parent specification.

The repository is private and Issues are enabled. Pull requests are not a request
surface for triage.
