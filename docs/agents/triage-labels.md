# Triage Labels

Before applying a label, read the repository's current labels:

```sh
gh label list --limit 100 --json name,description
```

Use existing labels with their current meaning. The repository provides
`ready-for-agent` for fully specified agent work and `wontfix` for work that will
not be actioned.

For any triage role with no matching repository label, record the state and next
action in the issue body or comment. Canonical role names are not evidence that a
same-name repository label exists.
