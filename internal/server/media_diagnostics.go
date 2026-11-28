package server

import (
	"errors"
	"net/http"
	"strings"
)

type mediaBrowserCandidate struct {
	Path          string `json:"path"`
	DirectoryPath string `json:"directory_path,omitempty"`
	AnchorPath    string `json:"anchor_path,omitempty"`
	Kind          string `json:"kind,omitempty"`
	MediaID       string `json:"media_id,omitempty"`
	SeriesKey     string `json:"series_key,omitempty"`
}

type mediaBrowserEvent struct {
	Event          string                  `json:"event"`
	NavID          string                  `json:"nav_id"`
	Title          string                  `json:"title,omitempty"`
	From           string                  `json:"from,omitempty"`
	To             string                  `json:"to,omitempty"`
	CurrentPath    string                  `json:"current_path,omitempty"`
	CatalogItems   int                     `json:"catalog_items,omitempty"`
	ScopeItems     int                     `json:"scope_items,omitempty"`
	FilteredItems  int                     `json:"filtered_items,omitempty"`
	ScopeUnits     int                     `json:"scope_units,omitempty"`
	Folders        int                     `json:"folders,omitempty"`
	ActiveUnits    int                     `json:"active_units,omitempty"`
	Groups         int                     `json:"groups,omitempty"`
	ExpectedCards  int                     `json:"expected_cards,omitempty"`
	OperationCards int                     `json:"operation_cards,omitempty"`
	Inconsistent   bool                    `json:"inconsistent,omitempty"`
	Candidates     []mediaBrowserCandidate `json:"candidates,omitempty"`
}

func (s *Server) adminMediaBrowserEvent(w http.ResponseWriter, r *http.Request) {
	var event mediaBrowserEvent
	if err := decodeJSON(r, &event); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	event.Event = strings.ToLower(strings.TrimSpace(event.Event))
	event.NavID = diagnosticText(event.NavID, 80)
	if event.NavID == "" || (event.Event != "nav" && event.Event != "state" && event.Event != "render") {
		writeAPIError(w, http.StatusBadRequest, errors.New("媒体浏览诊断事件无效"))
		return
	}
	event.Title = diagnosticText(event.Title, 160)
	event.From = diagnosticText(event.From, 1024)
	event.To = diagnosticText(event.To, 1024)
	event.CurrentPath = diagnosticText(event.CurrentPath, 1024)
	if len(event.Candidates) > 12 {
		event.Candidates = event.Candidates[:12]
	}

	switch event.Event {
	case "nav":
		s.logger.Info("MEDIA_BROWSER_NAV", "nav_id", event.NavID, "title", event.Title, "from", event.From, "to", event.To)
	case "state":
		library := s.app.CachedMediaLibrary()
		s.logger.Info("MEDIA_BROWSER_API", "nav_id", event.NavID, "returned_items", len(library.Items),
			"index_ready", library.IndexReady, "index_refreshing", library.Refreshing)
		s.logger.Info("MEDIA_BROWSER_STATE", "nav_id", event.NavID, "current_path", event.CurrentPath,
			"catalog_items", event.CatalogItems, "scope_items", event.ScopeItems,
			"filtered_items", event.FilteredItems, "scope_units", event.ScopeUnits,
			"folders", event.Folders, "active_units", event.ActiveUnits, "groups", event.Groups,
			"expected_cards", event.ExpectedCards)
		if event.Inconsistent {
			s.logger.Error("MEDIA_BROWSER_INCONSISTENCY", "nav_id", event.NavID,
				"current_path", event.CurrentPath, "scope_items", event.ScopeItems,
				"filtered_items", event.FilteredItems, "folders", event.Folders,
				"active_units", event.ActiveUnits, "groups", event.Groups,
				"message", "media items exist but no operation entities were produced")
			for _, candidate := range event.Candidates {
				s.logger.Warn("MEDIA_BROWSER_UNIT_DROPPED", "nav_id", event.NavID,
					"video_path", diagnosticText(candidate.Path, 1024),
					"directory_path", diagnosticText(candidate.DirectoryPath, 1024),
					"anchor_path", diagnosticText(candidate.AnchorPath, 1024),
					"kind", diagnosticText(candidate.Kind, 24), "media_id", diagnosticText(candidate.MediaID, 160),
					"series_key", diagnosticText(candidate.SeriesKey, 240), "reason", "operation_entity_not_produced")
			}
		}
	case "render":
		log := s.logger.Info
		if event.Inconsistent {
			log = s.logger.Error
		}
		log("MEDIA_BROWSER_RENDER", "nav_id", event.NavID, "groups", event.Groups,
			"expected_cards", event.ExpectedCards, "operation_cards", event.OperationCards,
			"inconsistent", event.Inconsistent)
	}
	writeAPI(w, http.StatusAccepted, map[string]bool{"logged": true})
}

func diagnosticText(value string, maximum int) string {
	value = strings.TrimSpace(value)
	if len(value) > maximum {
		return value[:maximum]
	}
	return value
}
