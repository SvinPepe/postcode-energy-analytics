-- Синтетические ОПС. Все объёмы относятся к холодной питьевой воде.
INSERT INTO branches (branch_id, name, region_id, area_m2) VALUES
    ('branch-a','Отделение А','77',120),
    ('branch-b','Отделение Б','77',150)
ON CONFLICT DO NOTHING;
INSERT INTO meters VALUES
    ('water-a-01','branch-a','water','м³'),
    ('water-b-01','branch-b','water','м³')
ON CONFLICT DO NOTHING;
INSERT INTO readings VALUES
    ('water-a-01','2026-08-31',1000), ('water-a-01','2026-09-30',1020),
    ('water-a-01','2026-10-31',1039),
    ('water-b-01','2026-08-31',1220), ('water-b-01','2026-09-30',1240),
    ('water-b-01','2026-10-31',1268)
ON CONFLICT DO NOTHING;
-- Полуоткрытые интервалы применимости, Москва, прочие потребители без НДС.
INSERT INTO tariffs VALUES
    ('msk-water-sep','77','water','м³','Прочие потребители',false,'2026-01-01','2026-10-01',54.81,
     'https://www.mos.ru/upload/documents/docs/4677/Prikazot16122025_DPR-TR-334_25-ghvb2.pdf'),
    ('msk-water-oct','77','water','м³','Прочие потребители',false,'2026-10-01','2027-01-01',60.48,
     'https://www.mos.ru/upload/documents/docs/4677/Prikazot16122025_DPR-TR-334_25-ghvb2.pdf')
ON CONFLICT DO NOTHING;
