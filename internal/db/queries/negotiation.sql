-- name: GetNegotiationTrip :one
SELECT t.*
FROM trips AS t
JOIN plan_versions AS v ON v.trip_id = t.id
WHERE t.id = sqlc.arg(id)
  AND (
      t.owner_id = sqlc.arg(user_id)
      OR EXISTS (
          SELECT 1
          FROM trip_members AS m
          WHERE m.trip_id = t.id
            AND m.user_id = sqlc.arg(user_id)
      )
  );

-- name: ListNegotiationMembers :many
WITH members AS (
    SELECT owner_id AS user_id
    FROM trips
    WHERE id = sqlc.arg(trip_id)
    UNION
    SELECT user_id
    FROM trip_members
    WHERE trip_id = sqlc.arg(trip_id)
)
SELECT user_id, user_id = sqlc.arg(user_id)::text AS is_self
FROM members
ORDER BY user_id;

-- name: GetNegotiationCursor :one
SELECT COALESCE(max(id), 0)::bigint AS cursor
FROM trip_negotiation_events
WHERE trip_id = $1;

-- name: CreateNegotiationEvent :one
INSERT INTO trip_negotiation_events (trip_id, kind, object_id)
VALUES ($1, $2, $3)
RETURNING *;

-- name: ListRecentDiscussionMessages :many
SELECT *
FROM trip_discussion_messages
WHERE trip_id = $1
ORDER BY sequence DESC
LIMIT $2;

-- name: ListDiscussionMessagesBefore :many
SELECT *
FROM trip_discussion_messages
WHERE trip_id = sqlc.arg(trip_id)
  AND (
      sqlc.arg(before_sequence)::bigint = 0
      OR sequence < sqlc.arg(before_sequence)::bigint
  )
ORDER BY sequence DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: CreateDiscussionMessage :one
INSERT INTO trip_discussion_messages (
    id,
    trip_id,
    role,
    author_id,
    content,
    reference_type,
    reference_id
) VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: CountDiscussionMessages :one
SELECT count(*)
FROM trip_discussion_messages
WHERE trip_id = sqlc.arg(trip_id)
  AND id = ANY(sqlc.arg(ids)::text[]);

-- name: CreateAICall :one
INSERT INTO trip_ai_calls (
    id,
    trip_id,
    requester_id,
    task,
    status,
    prompt_message_id
) VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: SucceedAICall :one
UPDATE trip_ai_calls
SET status = 'succeeded',
    reply_message_id = sqlc.arg(reply_message_id),
    completed_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
RETURNING *;

-- name: FailAICall :one
UPDATE trip_ai_calls
SET status = 'failed',
    failure_code = sqlc.arg(failure_code),
    completed_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
RETURNING *;

-- name: ListRecentAICalls :many
SELECT *
FROM trip_ai_calls
WHERE trip_id = $1
ORDER BY created_at DESC, id DESC
LIMIT $2;

-- name: CreateMemberRequirement :one
INSERT INTO trip_member_requirements (
    id,
    trip_id,
    member_id,
    strength,
    status,
    text,
    constraint_kind,
    constraint_value,
    amount_minor
) VALUES ($1, $2, $3, $4, 'active', $5, $6, $7, $8)
RETURNING *;

-- name: ListActiveMemberRequirements :many
SELECT *
FROM trip_member_requirements
WHERE trip_id = $1
  AND status = 'active'
ORDER BY created_at, id;

-- name: WithdrawMemberRequirement :one
UPDATE trip_member_requirements
SET status = 'withdrawn',
    withdrawn_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
  AND member_id = sqlc.arg(member_id)
  AND status = 'active'
RETURNING *;

-- name: CreatePosition :one
INSERT INTO trip_position_events (
    trip_id,
    member_id,
    target_type,
    target_id,
    stance
) VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListCurrentPositions :many
SELECT DISTINCT ON (member_id, target_type, target_id)
    id, trip_id, member_id, target_type, target_id, stance, created_at
FROM trip_position_events
WHERE trip_id = $1
ORDER BY member_id, target_type, target_id, id DESC;

-- name: CandidateExists :one
SELECT EXISTS (
    SELECT 1
    FROM trip_place_candidates
    WHERE trip_id = sqlc.arg(trip_id)
      AND id = sqlc.arg(id)
);

-- name: PendingProposalExists :one
SELECT EXISTS (
    SELECT 1
    FROM trip_plan_proposals
    WHERE trip_id = sqlc.arg(trip_id)
      AND id = sqlc.arg(id)
      AND status = 'pending'
);

-- name: PlanRevisionExists :one
SELECT EXISTS (
    SELECT 1
    FROM trip_plan_revisions AS r
    WHERE r.trip_id = sqlc.arg(trip_id)
      AND r.revision = sqlc.arg(target_revision)
    UNION ALL
    SELECT 1
    FROM plan_versions AS v
    JOIN trips AS t ON t.id = v.trip_id
    WHERE v.trip_id = sqlc.arg(trip_id)
      AND COALESCE(
          (SELECT min(r2.revision) - 1 FROM trip_plan_revisions AS r2 WHERE r2.trip_id = v.trip_id),
          t.revision
      ) = sqlc.arg(target_revision)
);

-- name: CreatePlaceCandidate :one
INSERT INTO trip_place_candidates (
    id,
    trip_id,
    name,
    status,
    source_message_ids,
    created_by
) VALUES ($1, $2, $3, 'suggested', $4, $5)
RETURNING *;

-- name: ListPlaceCandidates :many
SELECT *
FROM trip_place_candidates
WHERE trip_id = $1
ORDER BY created_at, id;

-- name: ResolvePlaceCandidate :one
UPDATE trip_place_candidates
SET status = 'resolved',
    place_id = sqlc.arg(place_id),
    place_name = sqlc.arg(place_name),
    place_address = sqlc.arg(place_address),
    longitude = sqlc.arg(longitude),
    latitude = sqlc.arg(latitude),
    place_source = sqlc.arg(place_source),
    resolved_by = sqlc.arg(resolved_by),
    reason = sqlc.narg(reason),
    resolved_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
RETURNING *;

-- name: RejectPlaceCandidate :one
UPDATE trip_place_candidates
SET status = 'rejected',
    resolved_by = sqlc.arg(resolved_by),
    reason = sqlc.arg(reason),
    resolved_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
RETURNING *;

-- name: CreatePlanProposal :one
INSERT INTO trip_plan_proposals (
    id,
    trip_id,
    author_id,
    status,
    source,
    payload,
    problems
) VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListPlanProposals :many
SELECT *
FROM trip_plan_proposals
WHERE trip_id = $1
ORDER BY created_at DESC, id DESC;

-- name: GetPlanProposal :one
SELECT *
FROM trip_plan_proposals
WHERE trip_id = sqlc.arg(trip_id)
  AND id = sqlc.arg(id);

-- name: LockPlanProposal :one
SELECT *
FROM trip_plan_proposals
WHERE trip_id = sqlc.arg(trip_id)
  AND id = sqlc.arg(id)
FOR UPDATE;

-- name: ConfirmPlanProposal :one
UPDATE trip_plan_proposals
SET status = 'pending',
    problems = sqlc.arg(problems),
    updated_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
  AND author_id = sqlc.arg(author_id)
  AND status = 'awaiting_confirmation'
RETURNING *;

-- name: UpdatePlanProposalProblems :one
UPDATE trip_plan_proposals
SET problems = sqlc.arg(problems),
    updated_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
RETURNING *;

-- name: WithdrawPlanProposal :one
UPDATE trip_plan_proposals
SET status = 'withdrawn',
    updated_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
  AND author_id = sqlc.arg(author_id)
  AND status IN ('awaiting_confirmation', 'pending')
RETURNING *;

-- name: ApplyPlanProposal :one
UPDATE trip_plan_proposals
SET status = 'applied',
    applied_revision = sqlc.arg(applied_revision),
    problems = '[]'::jsonb,
    updated_at = now()
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
  AND author_id = sqlc.arg(author_id)
  AND status = 'pending'
RETURNING *;
