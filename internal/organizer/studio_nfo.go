package organizer

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// StudioRating is one rating entry parsed from an NFO.
type StudioRating struct {
	Name    string  `json:"name"`
	Value   float64 `json:"value"`
	Votes   int     `json:"votes"`
	Max     int     `json:"max,omitempty"`
	Default bool    `json:"default,omitempty"`
}

// StudioActor is one cast entry in an NFO plus its local .actors/ status.
type StudioActor struct {
	Name     string `json:"name"`
	Role     string `json:"role,omitempty"`
	Thumb    string `json:"thumb,omitempty"`
	Order    int    `json:"order,omitempty"`
	HasLocal bool   `json:"hasLocal"`
}

// StudioNFO holds the editable metadata fields of a movie or tvshow NFO.
type StudioNFO struct {
	Title          string         `json:"title"`
	OriginalTitle  string         `json:"originalTitle"`
	SortTitle      string         `json:"sortTitle"`
	Year           int            `json:"year"`
	Premiered      string         `json:"premiered"`
	Runtime        int            `json:"runtime"`
	Tagline        string         `json:"tagline"`
	Plot           string         `json:"plot"`
	OfficialRating string         `json:"officialRating"`
	Set            string         `json:"set"`
	Status         string         `json:"status,omitempty"`
	TMDbID         string         `json:"tmdbId"`
	IMDbID         string         `json:"imdbId"`
	TVDbID         string         `json:"tvdbId,omitempty"`
	Genres         []string       `json:"genres"`
	Studios        []string       `json:"studios"`
	Countries      []string       `json:"countries"`
	Directors      []string       `json:"directors"`
	Writers        []string       `json:"writers"`
	Ratings        []StudioRating `json:"ratings,omitempty"`
	Actors         []StudioActor  `json:"actors,omitempty"`
}

type rawNFOSet struct {
	Name string `xml:"name"`
	Raw  string `xml:",chardata"`
}

type rawStudioNFO struct {
	Aired         string    `xml:"aired"`
	XMLName       xml.Name  `xml:""`
	Title         string    `xml:"title"`
	OriginalTitle string    `xml:"originaltitle"`
	SortTitle     string    `xml:"sorttitle"`
	Year          string    `xml:"year"`
	Premiered     string    `xml:"premiered"`
	Runtime       string    `xml:"runtime"`
	Tagline       string    `xml:"tagline"`
	Plot          string    `xml:"plot"`
	Outline       string    `xml:"outline"`
	MPAA          string    `xml:"mpaa"`
	Certification string    `xml:"certification"`
	Set           rawNFOSet `xml:"set"`
	Status        string    `xml:"status"`
	ID            string    `xml:"id"`
	TMDbID        string    `xml:"tmdbid"`
	IMDbID        string    `xml:"imdbid"`
	TVDbID        string    `xml:"tvdbid"`
	UniqueIDs     []struct {
		Type    string `xml:"type,attr"`
		Default bool   `xml:"default,attr"`
		Value   string `xml:",chardata"`
	} `xml:"uniqueid"`
	Genres    []string `xml:"genre"`
	Studios   []string `xml:"studio"`
	Countries []string `xml:"country"`
	Directors []string `xml:"director"`
	Writers   []string `xml:"credits"`
	Ratings   []struct {
		Name    string  `xml:"name,attr"`
		Max     int     `xml:"max,attr"`
		Default bool    `xml:"default,attr"`
		Value   float64 `xml:"value"`
		Votes   int     `xml:"votes"`
	} `xml:"ratings>rating"`
	Actors []struct {
		Name  string `xml:"name"`
		Role  string `xml:"role"`
		Thumb string `xml:"thumb"`
		Order int    `xml:"order"`
	} `xml:"actor"`
}

func cleanStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func readStudioNFO(path, dir string, findActor func(name, actorDir string) string) (StudioNFO, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return StudioNFO{}, false
	}
	return parseStudioNFO(data, dir, findActor)
}

func parseStudioNFO(data []byte, dir string, findActor func(name, actorDir string) string) (StudioNFO, bool) {
	if len(data) == 0 {
		return StudioNFO{}, false
	}
	var raw rawStudioNFO
	if err := xml.Unmarshal(data, &raw); err != nil {
		return StudioNFO{}, false
	}
	nfo := StudioNFO{
		Title:          strings.TrimSpace(raw.Title),
		OriginalTitle:  strings.TrimSpace(raw.OriginalTitle),
		SortTitle:      strings.TrimSpace(raw.SortTitle),
		Premiered:      strings.TrimSpace(raw.Premiered),
		Tagline:        strings.TrimSpace(raw.Tagline),
		Plot:           strings.TrimSpace(raw.Plot),
		OfficialRating: strings.TrimSpace(raw.MPAA),
		Status:         strings.TrimSpace(raw.Status),
		TMDbID:         strings.TrimSpace(raw.TMDbID),
		IMDbID:         strings.TrimSpace(raw.IMDbID),
		TVDbID:         strings.TrimSpace(raw.TVDbID),
		Genres:         cleanStrings(raw.Genres),
		Studios:        cleanStrings(raw.Studios),
		Countries:      cleanStrings(raw.Countries),
		Directors:      cleanStrings(raw.Directors),
		Writers:        cleanStrings(raw.Writers),
	}
	if nfo.Premiered == "" {
		nfo.Premiered = strings.TrimSpace(raw.Aired)
	}
	if nfo.Plot == "" {
		nfo.Plot = strings.TrimSpace(raw.Outline)
	}
	if nfo.OfficialRating == "" {
		nfo.OfficialRating = strings.TrimSpace(raw.Certification)
	}
	nfo.Set = strings.TrimSpace(raw.Set.Name)
	if nfo.Set == "" {
		nfo.Set = strings.TrimSpace(raw.Set.Raw)
	}
	nfo.Year, _ = strconv.Atoi(strings.TrimSpace(raw.Year))
	nfo.Runtime, _ = strconv.Atoi(strings.TrimSpace(raw.Runtime))
	for _, u := range raw.UniqueIDs {
		val := strings.TrimSpace(u.Value)
		if val == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(u.Type)) {
		case "tmdb":
			if nfo.TMDbID == "" {
				nfo.TMDbID = val
			}
		case "imdb":
			if nfo.IMDbID == "" {
				nfo.IMDbID = val
			}
		case "tvdb":
			if nfo.TVDbID == "" {
				nfo.TVDbID = val
			}
		}
	}
	if nfo.IMDbID == "" && strings.HasPrefix(strings.TrimSpace(raw.ID), "tt") {
		nfo.IMDbID = strings.TrimSpace(raw.ID)
	}
	for _, r := range raw.Ratings {
		nfo.Ratings = append(nfo.Ratings, StudioRating{
			Name:    r.Name,
			Value:   r.Value,
			Votes:   r.Votes,
			Max:     r.Max,
			Default: r.Default,
		})
	}
	actorDir := filepath.Join(dir, ".actors")
	for _, a := range raw.Actors {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			continue
		}
		hasLocal := findActor != nil && findActor(name, actorDir) != ""
		nfo.Actors = append(nfo.Actors, StudioActor{
			Name:     name,
			Role:     strings.TrimSpace(a.Role),
			Thumb:    strings.TrimSpace(a.Thumb),
			Order:    a.Order,
			HasLocal: hasLocal,
		})
	}
	return nfo, true
}

func xmlEscapeText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// patchXMLSingleTag replaces or inserts a top-level simple scalar element
// inside a movie/tvshow NFO without disturbing surrounding comments or tags.
func patchXMLSingleTag(doc, rootTag, tag, value string) string {
	eol := "\n"
	if strings.Contains(doc, "\r\n") {
		eol = "\r\n"
	}
	// Match both self-closing <tag/> and <tag>...</tag>
	re := regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(tag) + `\b[^/>]*/>|<` + regexp.QuoteMeta(tag) + `\b[^>]*>.*?</` + regexp.QuoteMeta(tag) + `>`)
	if loc := re.FindStringIndex(doc); loc != nil {
		lineStart := strings.LastIndexByte(doc[:loc[0]], '\n') + 1
		prefix := doc[lineStart:loc[0]]
		ownLine := strings.TrimSpace(prefix) == ""
		if value == "" {
			if !ownLine {
				return doc[:loc[0]] + doc[loc[1]:]
			}
			end := loc[1]
			if end < len(doc) && doc[end] == '\r' {
				end++
			}
			if end < len(doc) && doc[end] == '\n' {
				end++
			}
			return doc[:lineStart] + doc[end:]
		}
		if !ownLine {
			return doc[:loc[0]] + "<" + tag + ">" + xmlEscapeText(value) + "</" + tag + ">" + doc[loc[1]:]
		}
		replacement := prefix + "<" + tag + ">" + xmlEscapeText(value) + "</" + tag + ">"
		return doc[:lineStart] + replacement + doc[loc[1]:]
	}
	if value == "" {
		return doc
	}
	return insertBeforeCloseRoot(doc, rootTag, "  <"+tag+">"+xmlEscapeText(value)+"</"+tag+">"+eol)
}

func patchXMLSet(doc, rootTag, setName string) string {
	eol := "\n"
	if strings.Contains(doc, "\r\n") {
		eol = "\r\n"
	}
	re := regexp.MustCompile(`(?s)[ \t]*<set\b[^>]*>.*?</set>[ \t]*\r?\n?|[ \t]*<set\b[^>]*/>[ \t]*\r?\n?`)
	if setName == "" {
		return re.ReplaceAllString(doc, "")
	}
	block := "  <set>" + eol + "    <name>" + xmlEscapeText(setName) + "</name>" + eol + "  </set>" + eol
	if loc := re.FindStringIndex(doc); loc != nil {
		return doc[:loc[0]] + block + doc[loc[1]:]
	}
	return insertBeforeCloseRoot(doc, rootTag, block)
}

func patchXMLListTag(doc, rootTag, tag string, values []string) string {
	eol := "\n"
	if strings.Contains(doc, "\r\n") {
		eol = "\r\n"
	}
	re := regexp.MustCompile(`(?s)[ \t]*<` + regexp.QuoteMeta(tag) + `\b[^>]*>.*?</` + regexp.QuoteMeta(tag) + `>[ \t]*\r?\n?|[ \t]*<` + regexp.QuoteMeta(tag) + `\b[^>]*/>[ \t]*\r?\n?`)
	locs := re.FindAllStringIndex(doc, -1)
	var block strings.Builder
	for _, v := range cleanStrings(values) {
		block.WriteString("  <")
		block.WriteString(tag)
		block.WriteString(">")
		block.WriteString(xmlEscapeText(v))
		block.WriteString("</")
		block.WriteString(tag)
		block.WriteString(">")
		block.WriteString(eol)
	}
	if len(locs) > 0 {
		// Insert replacement block at first occurrence, remove all old occurrences.
		var out strings.Builder
		last := 0
		for i, loc := range locs {
			out.WriteString(doc[last:loc[0]])
			if i == 0 {
				out.WriteString(block.String())
			}
			last = loc[1]
		}
		out.WriteString(doc[last:])
		return out.String()
	}
	if block.Len() == 0 {
		return doc
	}
	return insertBeforeCloseRoot(doc, rootTag, block.String())
}

func patchXMLUniqueID(doc, rootTag, idType, value string) string {
	eol := "\n"
	if strings.Contains(doc, "\r\n") {
		eol = "\r\n"
	}
	re := regexp.MustCompile(`(?i)[ \t]*<uniqueid\b[^>]*\btype="` + regexp.QuoteMeta(idType) + `"[^>]*>[^<]*</uniqueid>[ \t]*\r?\n?`)
	if value == "" {
		return re.ReplaceAllString(doc, "")
	}
	line := fmt.Sprintf(`  <uniqueid default="false" type="%s">%s</uniqueid>%s`, idType, xmlEscapeText(value), eol)
	if loc := re.FindStringIndex(doc); loc != nil {
		// Keep default="true" if the existing tag had it
		if strings.Contains(strings.ToLower(doc[loc[0]:loc[1]]), `default="true"`) {
			line = fmt.Sprintf(`  <uniqueid default="true" type="%s">%s</uniqueid>%s`, idType, xmlEscapeText(value), eol)
		}
		return doc[:loc[0]] + line + doc[loc[1]:]
	}
	// Insert after last existing <uniqueid> if present, else before closing root
	reAny := regexp.MustCompile(`(?i)[ \t]*<uniqueid\b[^>]*>[^<]*</uniqueid>[ \t]*\r?\n?`)
	locs := reAny.FindAllStringIndex(doc, -1)
	if len(locs) > 0 {
		at := locs[len(locs)-1][1]
		return doc[:at] + line + doc[at:]
	}
	return insertBeforeCloseRoot(doc, rootTag, line)
}

func patchXMLActors(doc, rootTag string, actors []nfoPerson) string {
	eol := "\n"
	if strings.Contains(doc, "\r\n") {
		eol = "\r\n"
	}
	re := regexp.MustCompile(`(?s)[ \t]*<actor\b[^>]*>.*?</actor>[ \t]*\r?\n?`)
	locs := re.FindAllStringIndex(doc, -1)
	var block strings.Builder
	for _, a := range actors {
		block.WriteString("  <actor>" + eol)
		block.WriteString("    <name>" + xmlEscapeText(a.Name) + "</name>" + eol)
		if a.Role != "" {
			block.WriteString("    <role>" + xmlEscapeText(a.Role) + "</role>" + eol)
		}
		if a.Thumb != "" {
			block.WriteString("    <thumb>" + xmlEscapeText(a.Thumb) + "</thumb>" + eol)
		}
		block.WriteString(fmt.Sprintf("    <order>%d</order>%s", a.Order, eol))
		block.WriteString("  </actor>" + eol)
	}
	if len(locs) > 0 {
		var out strings.Builder
		last := 0
		for i, loc := range locs {
			out.WriteString(doc[last:loc[0]])
			if i == 0 {
				out.WriteString(block.String())
			}
			last = loc[1]
		}
		out.WriteString(doc[last:])
		return out.String()
	}
	if block.Len() == 0 {
		return doc
	}
	return insertBeforeCloseRoot(doc, rootTag, block.String())
}

func insertBeforeCloseRoot(doc, rootTag, snippet string) string {
	closeTag := "</" + rootTag + ">"
	idx := strings.LastIndex(doc, closeTag)
	if idx < 0 {
		return doc
	}
	prefix := doc[:idx]
	if prefix != "" && !strings.HasSuffix(prefix, "\n") {
		prefix += "\n"
	}
	return prefix + snippet + doc[idx:]
}

// applyStudioNFOPatch updates an existing NFO XML text with the given StudioNFO
// fields while preserving all untouched XML elements (ratings, fanart, watched,
// fileinfo, comments, etc.), or builds a fresh NFO if existing is empty.
func applyStudioNFOPatch(existing, kind string, in StudioNFO) (string, error) {
	rootTag := "movie"
	if kind == "tv" {
		rootTag = "tvshow"
	}
	doc := existing
	if strings.TrimSpace(doc) == "" {
		doc = fmt.Sprintf("<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>\n<!--created by Popcorn Studio-->\n<%s>\n</%s>\n", rootTag, rootTag)
	}
	doc = patchXMLSingleTag(doc, rootTag, "title", strings.TrimSpace(in.Title))
	doc = patchXMLSingleTag(doc, rootTag, "originaltitle", strings.TrimSpace(in.OriginalTitle))
	doc = patchXMLSingleTag(doc, rootTag, "sorttitle", strings.TrimSpace(in.SortTitle))
	if in.Year > 0 {
		doc = patchXMLSingleTag(doc, rootTag, "year", strconv.Itoa(in.Year))
	} else {
		doc = patchXMLSingleTag(doc, rootTag, "year", "")
	}
	doc = patchXMLSingleTag(doc, rootTag, "premiered", strings.TrimSpace(in.Premiered))
	if in.Runtime > 0 {
		doc = patchXMLSingleTag(doc, rootTag, "runtime", strconv.Itoa(in.Runtime))
	} else {
		doc = patchXMLSingleTag(doc, rootTag, "runtime", "")
	}
	doc = patchXMLSingleTag(doc, rootTag, "tagline", strings.TrimSpace(in.Tagline))
	doc = patchXMLSingleTag(doc, rootTag, "plot", strings.TrimSpace(in.Plot))
	doc = patchXMLSingleTag(doc, rootTag, "mpaa", strings.TrimSpace(in.OfficialRating))
	doc = patchXMLSingleTag(doc, rootTag, "certification", strings.TrimSpace(in.OfficialRating))
	if kind == "movie" {
		doc = patchXMLSet(doc, rootTag, strings.TrimSpace(in.Set))
	} else if strings.TrimSpace(in.Status) != "" {
		doc = patchXMLSingleTag(doc, rootTag, "status", strings.TrimSpace(in.Status))
	}
	doc = patchXMLListTag(doc, rootTag, "genre", in.Genres)
	doc = patchXMLListTag(doc, rootTag, "studio", in.Studios)
	doc = patchXMLListTag(doc, rootTag, "country", in.Countries)
	if kind == "movie" {
		doc = patchXMLListTag(doc, rootTag, "director", in.Directors)
		doc = patchXMLListTag(doc, rootTag, "credits", in.Writers)
	}
	tmdbID := strings.TrimSpace(in.TMDbID)
	imdbID := strings.TrimSpace(in.IMDbID)
	tvdbID := strings.TrimSpace(in.TVDbID)
	doc = patchXMLSingleTag(doc, rootTag, "tmdbid", tmdbID)
	doc = patchXMLUniqueID(doc, rootTag, "tmdb", tmdbID)
	doc = patchXMLUniqueID(doc, rootTag, "imdb", imdbID)
	if kind == "tv" {
		doc = patchXMLUniqueID(doc, rootTag, "tvdb", tvdbID)
	}
	if !wellFormedXML(doc) {
		return "", fmt.Errorf("patched NFO XML is not well-formed")
	}
	return doc, nil
}

func writeAtomicFile(path string, data []byte) error {
	return writeAtomicDocument(path, data, false)
}

func writeAtomicDocument(path string, data []byte, exclusive bool) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.popcorn-tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if exclusive {
		defer os.Remove(tmp)
		return publishFileExclusive(tmp, path)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
