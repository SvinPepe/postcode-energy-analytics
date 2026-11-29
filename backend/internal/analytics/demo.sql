-- Synthetic context only: these values never change the anomaly detector.
INSERT INTO monthly_attendance(branch_id,period,open_days,open_hours,visitors,context,source)
SELECT b.branch_id,p.period,26,234,b.visitors,'','synthetic_demo'
FROM (VALUES ('branch-a',1000),('branch-b',800),('branch-peer-1',900),('branch-peer-2',1000),('branch-peer-3',1100)) AS b(branch_id,visitors)
CROSS JOIN (VALUES ('2026-09'),('2026-10')) AS p(period)
ON CONFLICT DO NOTHING;

INSERT INTO monthly_weather(region_id,period,station_proxy,normal_temperature_c,mean_temperature_c,hdd18,cdd22,source) VALUES
('77','2026-09','Москва · синтетический пример',11.3,12.5,165,0,'synthetic_demo'),
('77','2026-10','Москва · синтетический пример',6.0,5.6,384.4,0,'synthetic_demo')
ON CONFLICT DO NOTHING;
