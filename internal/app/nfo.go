package app

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

const maxNFOSize = 2 << 20

type nfoUniqueID struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

type nfoDocument struct {
	XMLName       xml.Name
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle"`
	ShowTitle     string        `xml:"showtitle"`
	Plot          string        `xml:"plot"`
	Outline       string        `xml:"outline"`
	Tagline       string        `xml:"tagline"`
	Genres        []string      `xml:"genre"`
	Rating        float64       `xml:"rating"`
	Runtime       int           `xml:"runtime"`
	Premiered     string        `xml:"premiered"`
	Year          int           `xml:"year"`
	Season        int           `xml:"season"`
	Episode       int           `xml:"episode"`
	ID            string        `xml:"id"`
	IMDBID        string        `xml:"imdbid"`
	TMDBID        string        `xml:"tmdbid"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid"`
}

type nfoMetadata struct {
	Title, OriginalTitle, IMDBID, TMDBID, Source string
	SeriesIMDBID, SeriesTMDBID                   string
	EpisodeIMDBID, EpisodeTMDBID                 string
	Overview, Tagline, Premiered                 string
	EpisodeTitle, EpisodeOverview                string
	Genres                                       []string
	Rating                                       float64
	Runtime                                      int
	Year, Season, Episode                        int
}

type nfoReader func(string) (nfoDocument, bool)

func mediaIdentityWithNFO(root, videoPath, name string) mediaIdentityInfo {
	return mediaIdentityWithNFOReader(root, videoPath, name, readNFO)
}

func mediaIdentityWithNFOReader(root, videoPath, name string, reader nfoReader) mediaIdentityInfo {
	identity := mediaIdentity(root, videoPath, name)
	sidecarPath := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".nfo"
	if document, ok := reader(sidecarPath); ok && isEpisodeNFO(document) && identity.kind != "episode" {
		identity.kind = "episode"
		if identity.season == 0 {
			identity.season = document.Season
		}
		if identity.episode == 0 {
			identity.episode = document.Episode
		}
		identity.seriesTitle = strings.TrimSpace(filepath.Base(identity.directoryPath))
		identity.title = identity.seriesTitle
	}
	metadata := nfoMetadataForVideo(root, videoPath, identity, reader)
	if metadata.Title != "" {
		identity.title = metadata.Title
		if identity.kind == "episode" {
			identity.seriesTitle = metadata.Title
		}
	}
	identity.originalTitle = metadata.OriginalTitle
	identity.imdbID = metadata.IMDBID
	identity.tmdbID = metadata.TMDBID
	identity.seriesIMDBID = metadata.SeriesIMDBID
	identity.seriesTMDBID = metadata.SeriesTMDBID
	identity.episodeIMDBID = metadata.EpisodeIMDBID
	identity.episodeTMDBID = metadata.EpisodeTMDBID
	identity.metadataSource = metadata.Source
	identity.overview = metadata.Overview
	identity.tagline = metadata.Tagline
	identity.genres = append([]string(nil), metadata.Genres...)
	identity.rating = metadata.Rating
	identity.runtime = metadata.Runtime
	identity.premiered = metadata.Premiered
	identity.episodeTitle = metadata.EpisodeTitle
	identity.episodeOverview = metadata.EpisodeOverview
	if metadata.Year > 0 {
		identity.year = metadata.Year
	}
	if metadata.Season > 0 {
		identity.season = metadata.Season
	}
	if metadata.Episode > 0 {
		identity.episode = metadata.Episode
	}
	if identity.kind == "episode" {
		identity.seriesKey = strings.ToLower(filepath.ToSlash(identity.directoryPath) + "|" + identity.seriesTitle)
	}
	return identity
}

func nfoMetadataForVideo(root, videoPath string, identity mediaIdentityInfo, reader nfoReader) nfoMetadata {
	if identity.kind != "episode" {
		for _, candidate := range movieNFOCandidates(videoPath) {
			if document, ok := reader(candidate); ok {
				return metadataFromNFO(document, candidate, false)
			}
		}
		return nfoMetadata{}
	}

	var series nfoMetadata
	for _, candidate := range tvShowNFOCandidates(root, videoPath, identity.directoryPath) {
		if document, ok := reader(candidate); ok {
			series = metadataFromNFO(document, candidate, true)
			break
		}
	}
	series.SeriesIMDBID = series.IMDBID
	series.SeriesTMDBID = series.TMDBID
	episodePath := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".nfo"
	episodeDocument, hasEpisode := reader(episodePath)
	if !hasEpisode {
		return series
	}
	episode := metadataFromNFO(episodeDocument, episodePath, true)
	series.EpisodeIMDBID = episode.IMDBID
	series.EpisodeTMDBID = episode.TMDBID
	series.EpisodeTitle = cleanNFOText(episodeDocument.Title)
	series.EpisodeOverview = firstNFOText(episodeDocument.Plot, episodeDocument.Outline)
	if episodeDocument.ShowTitle != "" {
		series.Title = cleanNFOText(episodeDocument.ShowTitle)
	}
	if episode.IMDBID != "" {
		series.IMDBID = episode.IMDBID
	}
	if episode.TMDBID != "" {
		series.TMDBID = episode.TMDBID
	}
	if episode.Year > 0 {
		series.Year = episode.Year
	}
	if episode.Season > 0 {
		series.Season = episode.Season
	}
	if episode.Episode > 0 {
		series.Episode = episode.Episode
	}
	series.Source = episodePath
	return series
}

func isEpisodeNFO(document nfoDocument) bool {
	return strings.EqualFold(strings.TrimSpace(document.XMLName.Local), "episodedetails") || document.Episode > 0
}

func movieNFOCandidates(videoPath string) []string {
	directory := filepath.Dir(videoPath)
	stem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	return uniquePaths([]string{
		filepath.Join(directory, stem+".nfo"),
		filepath.Join(directory, "movie.nfo"),
		filepath.Join(directory, filepath.Base(directory)+".nfo"),
	})
}

func tvShowNFOCandidates(root, videoPath, groupDirectory string) []string {
	start := filepath.Dir(videoPath)
	stop := filepath.Clean(root)
	candidates := make([]string, 0, 4)
	for directory := start; ; directory = filepath.Dir(directory) {
		candidates = append(candidates, filepath.Join(directory, "tvshow.nfo"))
		if directory == stop || directory == filepath.Dir(directory) || (root != "" && !pathWithinRoot(stop, directory)) {
			break
		}
	}
	if groupDirectory != "" {
		candidates = append(candidates, filepath.Join(groupDirectory, "tvshow.nfo"))
	}
	return uniquePaths(candidates)
}

func uniquePaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	output := make([]string, 0, len(paths))
	for _, path := range paths {
		path = filepath.Clean(path)
		if path == "." || seen[path] {
			continue
		}
		seen[path] = true
		output = append(output, path)
	}
	return output
}

func readNFO(path string) (nfoDocument, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxNFOSize {
		return nfoDocument{}, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nfoDocument{}, false
	}
	var document nfoDocument
	if err := xml.Unmarshal(content, &document); err != nil {
		return nfoDocument{}, false
	}
	return document, true
}

func newCachedNFOReader() nfoReader {
	type cachedResult struct {
		document nfoDocument
		ok       bool
	}
	cache := make(map[string]cachedResult)
	return func(path string) (nfoDocument, bool) {
		path = filepath.Clean(path)
		if result, exists := cache[path]; exists {
			return result.document, result.ok
		}
		document, ok := readNFO(path)
		cache[path] = cachedResult{document: document, ok: ok}
		return document, ok
	}
}

func metadataFromNFO(document nfoDocument, path string, series bool) nfoMetadata {
	metadata := nfoMetadata{
		Title: cleanNFOText(document.Title), OriginalTitle: cleanNFOText(document.OriginalTitle),
		Year: document.Year, Season: document.Season, Episode: document.Episode, Source: path,
		IMDBID: cleanNFOID(document.IMDBID), TMDBID: cleanNumericNFOID(document.TMDBID),
		Overview: firstNFOText(document.Plot, document.Outline), Tagline: cleanNFOText(document.Tagline),
		Genres: cleanNFOGenres(document.Genres), Rating: document.Rating, Runtime: document.Runtime,
		Premiered: cleanNFOText(document.Premiered),
	}
	if series && document.ShowTitle != "" {
		metadata.Title = cleanNFOText(document.ShowTitle)
	}
	for _, uniqueID := range document.UniqueIDs {
		switch strings.ToLower(strings.TrimSpace(uniqueID.Type)) {
		case "imdb":
			metadata.IMDBID = cleanNFOID(uniqueID.Value)
		case "tmdb":
			metadata.TMDBID = cleanNumericNFOID(uniqueID.Value)
		}
	}
	if metadata.IMDBID == "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(document.ID)), "tt") {
		metadata.IMDBID = cleanNFOID(document.ID)
	}
	return metadata
}

func firstNFOText(values ...string) string {
	for _, value := range values {
		if cleaned := cleanNFOText(value); cleaned != "" {
			return cleaned
		}
	}
	return ""
}

func cleanNFOGenres(values []string) []string {
	seen := make(map[string]bool)
	genres := make([]string, 0, len(values))
	for _, value := range values {
		for _, candidate := range strings.FieldsFunc(value, func(character rune) bool {
			return character == '/' || character == '|' || character == ',' || character == '，'
		}) {
			candidate = cleanNFOText(candidate)
			key := strings.ToLower(candidate)
			if candidate == "" || seen[key] {
				continue
			}
			seen[key] = true
			genres = append(genres, candidate)
		}
	}
	return genres
}

func cleanNFOText(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func cleanNFOID(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(strings.ToLower(value), "tt") {
		if _, err := strconv.Atoi(value[2:]); err == nil {
			return strings.ToLower(value)
		}
	}
	return ""
}

func cleanNumericNFOID(value string) string {
	value = strings.TrimSpace(value)
	if number, err := strconv.Atoi(value); err == nil && number > 0 {
		return strconv.Itoa(number)
	}
	return ""
}

func mediaSearchRequest(settings model.Settings, identity mediaIdentityInfo, videoPath string) model.SearchRequest {
	title := strings.TrimSpace(identity.originalTitle)
	if title == "" {
		title = strings.TrimSpace(identity.title)
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	}
	query := title
	if identity.kind == "episode" && identity.episode > 0 {
		if identity.season > 0 {
			query += fmt.Sprintf(" S%02dE%02d", identity.season, identity.episode)
		} else {
			query += fmt.Sprintf(" E%02d", identity.episode)
		}
	} else if identity.year > 0 && !strings.Contains(query, strconv.Itoa(identity.year)) {
		query += " " + strconv.Itoa(identity.year)
	}
	return model.SearchRequest{
		Query: query, VideoPath: videoPath, Languages: strings.Join(settings.PreferredLanguages, ","),
		Year: identity.year, SeasonNumber: identity.season, EpisodeNumber: identity.episode,
		IMDBID: identity.imdbID, TMDBID: identity.tmdbID, MediaKind: identity.kind,
		SeriesIMDBID: identity.seriesIMDBID, SeriesTMDBID: identity.seriesTMDBID,
		EpisodeIMDBID: identity.episodeIMDBID, EpisodeTMDBID: identity.episodeTMDBID,
	}
}
