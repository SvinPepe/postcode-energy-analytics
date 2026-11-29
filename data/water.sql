-- Синтетические ОПС. Все объёмы относятся к холодной питьевой воде.
INSERT INTO branches (branch_id, name, region_id, area_m2) VALUES
    ('branch-a','Отделение А','77',120),
    ('branch-b','Отделение Б','77',150),
    ('branch-peer-1','Демо-аналог 1','77',150),
    ('branch-peer-2','Демо-аналог 2','77',150),
    ('branch-peer-3','Демо-аналог 3','77',150)
ON CONFLICT DO NOTHING;
-- Тип нужен для подбора аналогов. У А тип намеренно не задан: групповое
-- сравнение для него недоступно, что не мешает объяснить изменение тарифа.
INSERT INTO branch_details(branch_id,locality,type_id,address,floors,staff_count,timezone,heating_type,building_year,employee_id,manager_id,photo_path,photo_is_placeholder)
SELECT branch_id,'Москва','urban','Демонстрационный объект (вымышленный адрес)',1,2,'Europe/Moscow','district_heat',2000,
       'USR-DEMO-ANALYTICS-EMPLOYEE','USR-DEMO-ANALYTICS-MANAGER','',false
FROM branches WHERE branch_id IN ('branch-b','branch-peer-1','branch-peer-2','branch-peer-3')
ON CONFLICT DO NOTHING;
INSERT INTO meters VALUES
    ('water-a-01','branch-a','water','м³'),
    ('water-b-01','branch-b','water','м³'),
    ('water-peer-1','branch-peer-1','water','м³'),
    ('water-peer-2','branch-peer-2','water','м³'),
    ('water-peer-3','branch-peer-3','water','м³')
ON CONFLICT DO NOTHING;
INSERT INTO readings VALUES
    ('water-a-01','2026-08-31',1000), ('water-a-01','2026-09-30',1020),
    ('water-a-01','2026-10-31',1039),
    ('water-b-01','2026-06-30',1180), ('water-b-01','2026-07-31',1199),
    ('water-b-01','2026-08-31',1220), ('water-b-01','2026-09-30',1240),
    ('water-b-01','2026-10-31',1268),
    ('water-peer-1','2026-08-31',1000), ('water-peer-1','2026-09-30',1018), ('water-peer-1','2026-10-31',1040),
    ('water-peer-2','2026-08-31',1000), ('water-peer-2','2026-09-30',1019), ('water-peer-2','2026-10-31',1042),
    ('water-peer-3','2026-08-31',1000), ('water-peer-3','2026-09-30',1018), ('water-peer-3','2026-10-31',1042)
ON CONFLICT DO NOTHING;
-- Полуоткрытые интервалы применимости, Москва, прочие потребители без НДС.
INSERT INTO tariffs VALUES
    ('msk-water-sep','77','water','м³','Прочие потребители',false,'2026-01-01','2026-10-01',54.81,
     'https://www.mos.ru/upload/documents/docs/4677/Prikazot16122025_DPR-TR-334_25-ghvb2.pdf'),
    ('msk-water-oct','77','water','м³','Прочие потребители',false,'2026-10-01','2027-01-01',60.48,
     'https://www.mos.ru/upload/documents/docs/4677/Prikazot16122025_DPR-TR-334_25-ghvb2.pdf')
ON CONFLICT DO NOTHING;
