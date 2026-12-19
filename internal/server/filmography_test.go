package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"popcorn/internal/auth"
)

func TestFilmography(t *testing.T) {
	a := newAuthGateTestApp(t)
	a.cfg.TMDbAPIKey = "test"
	_, err := a.store.DB().Exec(`
 INSERT INTO media_items(library_id,kind,path,title,sort_title,tmdb_id,size_bytes,mtime_unix)
 VALUES('movies','movie','/test/movie.mkv','Film','film','42',1000,1);
 INSERT INTO media_shows(library_id,show_title,sort_title,tmdb_id) VALUES('shows','Local Series','series','42');`)
	if err != nil {
		t.Fatal(err)
	}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/person/73/combined_credits" || r.URL.Query().Get("language") != "de-DE" {
			t.Errorf("unexpected request %s", r.URL)
		}
		fmt.Fprint(w, `{"cast":[
 {"id":42,"media_type":"movie","title":"Film","release_date":"2019-01-02","character":"Lead"},
 {"id":42,"media_type":"movie","title":"Film","character":"Lead"},
 {"id":42,"media_type":"tv","name":"Series","first_air_date":"2022-05-01"},
 {"id":45,"media_type":"movie","title":"Excluded","adult":true}],
 "crew":[{"id":42,"media_type":"movie","title":"Film","job":"Director"},
 {"id":43,"media_type":"movie","title":"New","job":"Screenplay","department":"Writing","overview":"Synopsis"},
 {"id":44,"media_type":"movie","title":"Other","job":"Producer"}]}`)
	}))
	defer mock.Close()
	withTMDbBaseURL(t, mock.URL)
	for _, restricted := range []bool{false, true} {
		user := auth.User{RestrictLibraries: restricted, AllowedLibraries: []string{"movies"}}
		rows, err := a.filmography(t.Context(), user, 73, "de-DE")
		if err != nil || len(rows) != 3 {
			t.Fatalf("credits %v, error %v", rows, err)
		}
		tv, movie, missing := rows[0], rows[1], rows[2]
		if tv.Kind != "tv" || tv.InLibrary == restricted || (restricted && tv.LibraryTitle != "") || (!restricted && tv.LibraryTitle != "Local Series") {
			t.Fatalf("TV match %+v", tv)
		}
		if movie.LibraryID != "movies" || movie.LibraryItemID == 0 || movie.Year != 2019 || len(movie.Roles["Acting"]) != 1 || len(movie.Roles["Directing"]) != 1 {
			t.Fatalf("movie %+v", movie)
		}
		if missing.InLibrary || missing.Overview != "Synopsis" || len(missing.Roles["Writing"]) != 1 {
			t.Fatalf("missing %+v", missing)
		}
	}
}
