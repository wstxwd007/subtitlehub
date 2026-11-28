package server

import "net/http"

func (s *Server) adminBluraySelectPlaylist(w http.ResponseWriter, r *http.Request) {
	var request struct {
		MediaID    string `json:"media_id"`
		PlaylistID string `json:"playlist_id"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	item, err := s.app.SelectBlurayPlaylist(r.Context(), request.MediaID, request.PlaylistID)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAPI(w, http.StatusOK, item)
}
