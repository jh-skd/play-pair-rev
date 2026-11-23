-- +goose Up
-- Plans store provisional assumptions again instead of structured todos, so the
-- planner can publish without resolving every item. Databases that applied 00011
-- are converted back; databases that never applied it are unchanged.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.plan_assumption_payload(payload jsonb, plan_key text) RETURNS jsonb
LANGUAGE sql AS $$
    SELECT (payload - 'confirmed_todos') || jsonb_build_object(
        'confirmed_assumptions', COALESCE(payload->'confirmed_todos', '[]'::jsonb)
    ) || CASE WHEN jsonb_typeof(payload->plan_key) = 'object' THEN
        jsonb_build_object(plan_key, ((payload->plan_key) - 'todos') || jsonb_build_object(
            'assumptions', COALESCE((
                SELECT jsonb_agg(jsonb_build_object('id', item->>'id',
                    'text', COALESCE(NULLIF(item->>'description', ''), item->>'title')) ORDER BY ordinal)
                FROM jsonb_array_elements(payload->plan_key->'todos') WITH ORDINALITY AS todos(item, ordinal)
                WHERE item->>'kind' = 'confirmation' AND item->>'status' <> 'cancelled'
            ), '[]'::jsonb),
            'unresolved', COALESCE((
                SELECT jsonb_agg(COALESCE(NULLIF(item->>'description', ''), item->>'title') ORDER BY ordinal)
                FROM jsonb_array_elements(payload->plan_key->'todos') WITH ORDINALITY AS todos(item, ordinal)
                WHERE item->>'kind' <> 'confirmation' AND item->>'status' = 'pending'
            ), '[]'::jsonb)
        )) ELSE '{}'::jsonb END;
$$;
-- +goose StatementEnd

ALTER TABLE trips DISABLE TRIGGER trips_updated_at;
UPDATE trips SET planning_state = pg_temp.plan_assumption_payload(planning_state, 'draft');
ALTER TABLE trips ENABLE TRIGGER trips_updated_at;
ALTER TABLE trips ALTER COLUMN planning_state SET DEFAULT '{"messages":[],"confirmed_assumptions":[]}';
UPDATE plan_versions SET payload = pg_temp.plan_assumption_payload(payload, 'plan');
UPDATE trip_plan_revisions SET payload = pg_temp.plan_assumption_payload(payload, 'plan');
UPDATE trip_plan_proposals SET payload = pg_temp.plan_assumption_payload(payload, 'plan');
DROP FUNCTION pg_temp.plan_assumption_payload(jsonb, text);

-- +goose Down
-- Optional tasks and their completion history cannot be reconstructed.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.plan_todo_payload(payload jsonb, plan_key text) RETURNS jsonb
LANGUAGE sql AS $$
    SELECT (payload - 'confirmed_assumptions') || jsonb_build_object(
        'confirmed_todos', COALESCE((
            SELECT jsonb_agg('assumption:' || id ORDER BY ordinal)
            FROM jsonb_array_elements_text(COALESCE(NULLIF(payload->'confirmed_assumptions', 'null'), '[]'))
                WITH ORDINALITY AS confirmed(id, ordinal)
        ), '[]'::jsonb)
    ) || CASE WHEN jsonb_typeof(payload->plan_key) = 'object' THEN
        jsonb_build_object(plan_key,
            ((payload->plan_key) - 'unresolved' - 'assumptions') || jsonb_build_object('todos',
                COALESCE((
                    SELECT jsonb_agg(jsonb_build_object(
                        'id', 'assumption:' || (item->>'id'),
                        'kind', 'confirmation', 'subject', 'general',
                        'title', left(btrim(item->>'text'), 200), 'description', item->>'text',
                        'status', 'pending', 'blocks_publish', true
                    ) ORDER BY ordinal)
                    FROM jsonb_array_elements(COALESCE(NULLIF(payload->plan_key->'assumptions', 'null'), '[]'))
                        WITH ORDINALITY AS assumptions(item, ordinal)
                ), '[]'::jsonb) || COALESCE((
                    SELECT jsonb_agg(jsonb_build_object(
                        'id', 'question:' || ordinal, 'kind', 'information', 'subject', 'general',
                        'title', left(btrim(item), 200), 'description', item,
                        'status', 'pending', 'blocks_publish', true
                    ) ORDER BY ordinal)
                    FROM jsonb_array_elements_text(COALESCE(NULLIF(payload->plan_key->'unresolved', 'null'), '[]'))
                        WITH ORDINALITY AS questions(item, ordinal)
                ), '[]'::jsonb)
            )
        ) ELSE '{}'::jsonb END;
$$;
-- +goose StatementEnd

ALTER TABLE trips DISABLE TRIGGER trips_updated_at;
UPDATE trips SET planning_state = pg_temp.plan_todo_payload(planning_state, 'draft');
ALTER TABLE trips ENABLE TRIGGER trips_updated_at;
ALTER TABLE trips ALTER COLUMN planning_state SET DEFAULT '{"messages":[],"confirmed_todos":[]}';
UPDATE plan_versions SET payload = pg_temp.plan_todo_payload(payload, 'plan');
UPDATE trip_plan_revisions SET payload = pg_temp.plan_todo_payload(payload, 'plan');
UPDATE trip_plan_proposals SET payload = pg_temp.plan_todo_payload(payload, 'plan');
DROP FUNCTION pg_temp.plan_todo_payload(jsonb, text);
