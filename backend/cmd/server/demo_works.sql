-- Seed after monthly_usage is refreshed. Dedicated IDs let these examples
-- coexist with checks created from live analytics and preserve edits on restart.
WITH demo_cases (number, branch_id, period, assignee, due_date, recommendation) AS (
    VALUES
      (1, 'branch-a', '2026-10', NULL, NULL::date,
       'Осмотреть узел холодной воды и сверить показания с журналом отделения.'),
      (2, 'branch-a', '2026-09', 'Дежурный инженер', DATE '2026-12-02',
       'Проверить пломбу счётчика и выполнить контрольный съём показаний.'),
      (3, 'branch-b', '2026-09', NULL, NULL,
       'Проверить, полностью ли перекрывается кран в подсобном помещении.'),
      (4, 'branch-b', '2026-08', 'Техник отделения', DATE '2026-12-03',
       'Осмотреть соединения после счётчика и зафиксировать возможные подтёки.'),
      (5, 'branch-peer-1', '2026-10', 'Дежурный инженер', DATE '2026-12-04',
       'Сверить номер счётчика и дату следующей поверки.'),
      (6, 'branch-peer-2', '2026-10', NULL, NULL,
       'Уточнить время контрольного съёма показаний у ответственного сотрудника.'),
      (7, 'branch-peer-3', '2026-10', 'Техник отделения', DATE '2026-12-04',
       'Проверить состояние запорной арматуры рядом со счётчиком.')
), archive_months AS (
    SELECT DISTINCT ON (branch_id) branch_id, resource_id, period, calculation_id, quantity, unit
    FROM monthly_usage
    WHERE branch_id ~ '^OPS-(23|24|47)-(00[1-9]|01[0-2])$'
      AND period BETWEEN '2026-08' AND '2026-10' AND quantity IS NOT NULL
    ORDER BY branch_id, period DESC, (resource_id = 'water') DESC, resource_id
), examples AS (
    SELECT c.number, m.branch_id, m.resource_id, m.period, m.calculation_id, m.quantity, m.unit,
           c.assignee, c.due_date, c.recommendation
    FROM demo_cases c JOIN monthly_usage m USING (branch_id, period)
    WHERE m.resource_id = 'water'
    UNION ALL
    SELECT replace(substr(branch_id, 5), '-', '')::int AS number,
           branch_id, resource_id, period, calculation_id, quantity, unit,
           CASE WHEN right(branch_id, 1)::int % 2 = 0 THEN 'Дежурный инженер' END,
           CASE WHEN right(branch_id, 1)::int % 2 = 0 THEN DATE '2026-12-04' END,
           'Снять контрольное показание и сверить его с журналом отделения.'
    FROM archive_months
), fixtures AS (
    SELECT *, 'demo-ops-' || branch_id || '-' || period AS alert_id
    FROM examples
)
INSERT INTO work_orders(work_id, branch_id, alert_id, original_basis, status, assignee, due_date)
SELECT ('de000000-0000-4000-8000-' || lpad(number::text, 12, '0'))::uuid,
       branch_id, alert_id,
       jsonb_build_object(
           'branch_id', branch_id, 'resource_id', resource_id, 'period', period,
           'alert_id', alert_id, 'calculation_id', calculation_id, 'actual_quantity', quantity::text,
           'unit', unit, 'signals', '[]'::jsonb, 'queue', 'clarify_data', 'priority_rub', NULL,
           'money_status', 'no_comparable_rate', 'recommendation', recommendation, 'possible_effect', NULL
       ),
       CASE WHEN assignee IS NULL THEN 'requested' ELSE 'assigned' END,
       assignee, due_date
FROM fixtures
ON CONFLICT DO NOTHING;
