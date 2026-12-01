package assistant

import "encoding/json"

// Provider input is a bounded view of the authorized source. The complete source
// remains in Reply for inspection; omitted rows are explicitly labelled.
func providerSource(src Source) ([]byte, error) {
	if src.ID != "network" && src.ID != "branches" {
		return json.Marshal(src)
	}
	raw, err := json.Marshal(src.Data)
	if err != nil {
		return nil, err
	}
	var data any
	if err = json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	if src.ID == "branches" {
		rows, _ := data.([]any)
		src.Data = map[string]any{"items": projectRows(rows, 30, []string{"branch_id", "name", "region_id", "type_name", "address"}), "total": len(rows), "truncated": len(rows) > 30, "hint": "Если нужного объекта нет в списке, вызови branches с search по части названия, адресу или коду. Не выбирай первый объект вместо названного пользователем."}
	} else {
		src.Data = projectNetwork(data)
	}
	return json.Marshal(src)
}
func projectRows(rows []any, limit int, keys []string) []any {
	result := []any{}
	for _, v := range rows {
		if len(result) >= limit {
			break
		}
		row, ok := v.(map[string]any)
		if !ok {
			continue
		}
		projected := map[string]any{}
		for _, key := range keys {
			if value, ok := row[key]; ok {
				projected[key] = value
			}
		}
		result = append(result, projected)
	}
	return result
}
func projectNetwork(value any) any {
	data, ok := value.(map[string]any)
	if !ok {
		return value
	}
	if resources, ok := data["resources"].([]any); ok {
		items := []any{}
		for _, v := range resources {
			if part, ok := v.(map[string]any); ok {
				items = append(items, map[string]any{"id": part["id"], "title": part["title"], "data": projectNetwork(part["data"])})
			}
		}
		return map[string]any{"resources": items}
	}
	usage, _ := data["usage"].([]any)
	alerts, _ := data["alerts"].([]any)
	return map[string]any{
		"usage":       projectRows(usage, 10, []string{"branch_id", "resource_id", "period", "quantity", "unit", "cost_rub", "coverage", "cost_status", "quantity_per_m2"}),
		"alerts":      projectRows(alerts, 5, []string{"alert_id", "branch_id", "resource_id", "period", "unit", "queue", "priority_rub", "recommendation", "signals", "possible_effect"}),
		"total_usage": len(usage), "total_alerts": len(alerts), "truncated": len(usage) > 10 || len(alerts) > 5,
		"hint": "Это часть источников, не вся сеть. Для вопроса о конкретном объекте найди его через branches(search), затем вызови calculation/alerts/works с branch_id. Не считай непоказанные объекты проверенными и не считай непоказанные данные нулями.",
	}
}
