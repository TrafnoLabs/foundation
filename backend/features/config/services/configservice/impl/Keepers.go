package impl

import (
	"encoding/json"
	"net/http"
	"reflect"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/config/services/configservice"
)

// Keepers lists who gave each secret setting that is kept.
func (s *service) Keepers(args configservice.KeepersArgs) configservice.KeepersResponse {
	if args.Principal.Kind != features.PrincipalService {
		return configservice.KeepersResponse{Common: *args.Fail(http.StatusForbidden, log.Code("access_denied").New("only the server lists who keeps secrets"))}
	}
	var rows []config.Configuration
	tx := s.db.WithContext(args.Context())
	if err := tx.Where("value LIKE ? OR value LIKE ?", `%"$secret"%`, `%"$vault"%`).Order("id").Find(&rows).Error; err != nil {
		return configservice.KeepersResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	titles := map[string]string{}
	for _, sec := range config.Sections.All(s.registry) {
		titles[sec.ID] = sec.Title
	}
	resp := configservice.KeepersResponse{Common: features.OK()}
	for _, row := range rows {
		now := map[string]any{}
		_ = json.Unmarshal([]byte(row.Value), &now)
		open := placeholders("", now, map[string]any{})
		var past []config.ConfigurationRevision
		if err := tx.Where("configuration_id = ?", row.ID).Order("revision").Find(&past).Error; err != nil {
			return configservice.KeepersResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		// Who gave a secret made the revision that first has it as it is
		by := map[string]uint64{}
		for _, r := range past {
			was := map[string]any{}
			_ = json.Unmarshal([]byte(r.Value), &was)
			then := placeholders("", was, map[string]any{})
			for path, v := range open {
				if !reflect.DeepEqual(then[path], v) {
					delete(by, path)
				} else if _, known := by[path]; !known {
					by[path] = r.UpdatedBy
				}
			}
		}
		title := titles[row.Section]
		if title == "" {
			title = row.Section
		}
		for path := range open {
			user, ok := by[path]
			if !ok { // sealed again since, with a new key
				user = row.UpdatedBy
			}
			resp.Keepers = append(resp.Keepers, configservice.Keeper{UserID: user, Section: row.Section, Title: title, Path: path})
		}
	}
	return resp
}

// placeholders adds the secrets of a stored value to out by path.
func placeholders(path string, v map[string]any, out map[string]any) map[string]any {
	for k, x := range v {
		if config.IsPlaceholder(x) {
			out[config.Join(path, k)] = x
		} else if m, ok := x.(map[string]any); ok {
			placeholders(config.Join(path, k), m, out)
		}
	}
	return out
}
