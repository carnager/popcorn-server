package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type arrEndpoint struct {
	URL              string `json:"url"`
	APIKey           string `json:"apiKey,omitempty"`
	KeySet           bool   `json:"keySet,omitempty"`
	QualityProfileID int    `json:"qualityProfileId"`
	RootFolder       string `json:"rootFolder"`
}

type acquisitionProviders struct {
	Provider      string      `json:"provider"`
	Sonarr        arrEndpoint `json:"sonarr"`
	Radarr        arrEndpoint `json:"radarr"`
	SyncMonitored bool        `json:"syncMonitored"`
}

func storedProviders(all map[string]string) acquisitionProviders {
	var p acquisitionProviders
	if raw := all["acquisition.providers"]; raw != "" {
		if json.Unmarshal([]byte(raw), &p) != nil {
			return acquisitionProviders{Provider: "disabled"}
		}
	} else if all["acquisition.webhookUrl"] != "" || all["acquisition.apiToken"] != "" {
		p.Provider = "bridge"
	} else {
		p.Provider = "disabled"
	}
	return p
}

func (p acquisitionProviders) public() acquisitionProviders {
	for _, e := range []*arrEndpoint{&p.Sonarr, &p.Radarr} {
		e.KeySet = e.APIKey != ""
		e.APIKey = ""
	}
	return p
}

func (p acquisitionProviders) bridge() bool { return p.Provider == "bridge" || p.Provider == "fetch" }

func (e *arrEndpoint) prepare(old arrEndpoint) error {
	e.URL = strings.TrimRight(strings.TrimSpace(e.URL), "/")
	e.APIKey = strings.TrimSpace(e.APIKey)
	e.KeySet = false
	if e.URL == "" {
		*e = arrEndpoint{}
		return nil
	}
	u, err := url.Parse(e.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("use an HTTP(S) base URL without credentials, query or fragment")
	}
	// Never forward a stored key to a changed destination.
	if e.APIKey == "" && e.URL == old.URL {
		e.APIKey = old.APIKey
	}
	if e.APIKey == "" {
		return errors.New("enter an API key for this URL")
	}
	return nil
}

func (p *acquisitionProviders) prepare(old acquisitionProviders) error {
	switch p.Provider {
	case "bridge", "fetch", "disabled":
		p.Sonarr, p.Radarr, p.SyncMonitored = old.Sonarr, old.Radarr, old.SyncMonitored
	case "arr":
		for _, pair := range []struct {
			name string
			next *arrEndpoint
			prev arrEndpoint
		}{{"Sonarr", &p.Sonarr, old.Sonarr}, {"Radarr", &p.Radarr, old.Radarr}} {
			if err := pair.next.prepare(pair.prev); err != nil {
				return fmt.Errorf("%s: %w", pair.name, err)
			}
			if pair.next.URL != "" && (pair.next.QualityProfileID < 1 || strings.TrimSpace(pair.next.RootFolder) == "") {
				return fmt.Errorf("%s: select a quality profile and root folder", pair.name)
			}
		}
		if p.Sonarr.URL == "" {
			p.SyncMonitored = false
		}
		if p.Sonarr.URL == "" && p.Radarr.URL == "" {
			return errors.New("connect Sonarr or Radarr")
		}
	default:
		return errors.New("unknown acquisition provider")
	}
	return nil
}

var arrHTTP = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (e arrEndpoint) call(ctx context.Context, path string, body, out any) error {
	method := http.MethodGet
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, e.URL+"/api/v3/"+path, reader)
	if err != nil {
		return errors.New("invalid provider URL")
	}
	req.Header.Set("X-Api-Key", e.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := arrHTTP.Do(req)
	if err != nil {
		return errors.New("connection failed, check the service URL and network from popcornd")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("%s returned HTTP %d", strings.Split(path, "?")[0], res.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out); err != nil {
		return errors.New("unexpected API response, check the base URL")
	}
	return nil
}

type arrOptions struct {
	Profiles []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"profiles"`
	Roots []struct {
		Path string `json:"path"`
	} `json:"roots"`
}

func (a *App) adminArrOptions(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	var body struct {
		arrEndpoint
		Service string `json:"service"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || (body.Service != "sonarr" && body.Service != "radarr") || body.URL == "" {
		http.Error(w, "choose a service and base URL", 400)
		return
	}
	all, err := a.readAllAppSettings(r.Context())
	if err != nil {
		http.Error(w, "cannot load settings", 500)
		return
	}
	saved := storedProviders(all)
	old := saved.Sonarr
	if body.Service == "radarr" {
		old = saved.Radarr
	}
	if err := body.prepare(old); err != nil || body.URL == "" {
		http.Error(w, "enter a valid base URL and API key", 400)
		return
	}
	var status struct{ AppName string }
	var options arrOptions
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err = body.call(ctx, "system/status", nil, &status); err == nil && !strings.EqualFold(status.AppName, body.Service) {
		err = errors.New("URL points to the wrong service")
	}
	if err == nil {
		err = body.call(ctx, "qualityprofile", nil, &options.Profiles)
	}
	if err == nil {
		err = body.call(ctx, "rootfolder", nil, &options.Roots)
	}
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	if len(options.Profiles) == 0 || len(options.Roots) == 0 {
		http.Error(w, "configure a quality profile and root folder in the service first", 400)
		return
	}
	writeJSON(w, 200, options)
}
