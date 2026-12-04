

package main

import (
	"bytes"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func repoFile(t *testing.T, parts ...string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	return filepath.Join(append([]string{root}, parts...)...)
}

func TestMediaTemplate(t *testing.T) {
	set, err := template.ParseFiles(
		repoFile(t, "ui", "html", "base.html"),
		repoFile(t, "ui", "html", "pages", "media.html"),
	)
	if err != nil {
		t.Fatal(err)
	}
	page := struct {
		Lang, Path, Domain, Pitch string
		Year                      int
		DeckRU                    bool
	}{Lang: "en", Path: "/media", Year: 2026, Pitch: "en", DeckRU: false}

	var buf bytes.Buffer
	if err := set.ExecuteTemplate(&buf, "base", page); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{
		`href="/media?lang=en"`,
		`Media Kit`,
		`src="/static/media/pitch_en.mp4"`,
		`Ecosystem audio overview (Podcast)`,
		`src="/static/media/podcast_en.m4a"`,
		`download="podcast_en.m4a"`,
		`controls playsinline preload="metadata"`,
		`src="/static/media/infographic_en.png"`,
		`href="/static/media/deck_en.pdf"`,
		`href="/docs/patent_1259.pdf"`,
		`/media?lang=en&amp;pitch=ru`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("english page missing %s", want)
		}
	}
	if strings.Contains(html, "deck_ru.pdf") {
		t.Error("deck_ru.pdf shown before the file exists")
	}

	page.Lang = "ru"
	page.Pitch = "ru"
	page.DeckRU = true
	buf.Reset()
	if err := set.ExecuteTemplate(&buf, "base", page); err != nil {
		t.Fatal(err)
	}
	html = buf.String()
	for _, want := range []string{
		`Медиа-кит`,
		`src="/static/media/pitch_ru.mp4"`,
		`Аудио-обзор экосистемы (Подкаст)`,
		`src="/static/media/podcast_ru.m4a"`,
		`download="podcast_ru.m4a"`,
		`src="/static/media/infographic_ru.png"`,
		`href="/static/media/deck_ru.pdf"`,
		`Свидетельство на программу для ЭВМ № 1259`,
		`/media?lang=ru&amp;pitch=en`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("russian page missing %s", want)
		}
	}
}

func TestStudioIndustryModules(t *testing.T) {
	set, err := template.ParseFiles(
		repoFile(t, "ui", "html", "base.html"),
		repoFile(t, "ui", "html", "pages", "studio.html"),
	)
	if err != nil {
		t.Fatal(err)
	}
	page := struct {
		Lang, Path, Domain, ExportName, CSRF, Generated, Engine, Model, StudioNotice string
		Year                                                                         int
		Protocols                                                                    []struct{ Category, RiskLevel, AttackScenario string }
	}{Lang: "ru", Path: "/studio", Year: 2026, Engine: "ollama", Model: "qwen-2.5-72b-instruct"}

	var buf bytes.Buffer
	if err := set.ExecuteTemplate(&buf, "base", page); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{
		"Антифрод-сканер чеков и квитанций (P2P / QR)",
		"Комплаенс-фильтр переводов (НБКР КР)",
		"ИИ-оркестратор и контроль экспортной выручки (CEO & Export Guard)",
		"Тестировать в Telegram",
		"Открыть демо в Telegram",
		`href="https://t.me/kvantumsafe_p2p_bot"`,
		`href="https://t.me/kvantumsafe_nbkr_bot"`,
		`href="https://t.me/KvantumSafe_Lead_Bot"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("studio page missing %s", want)
		}
	}
	if strings.Contains(html, `href="#"`) || strings.Contains(html, "В разработке") {
		t.Fatal("studio page still has a stub link")
	}

	page.Lang = "en"
	buf.Reset()
	if err := set.ExecuteTemplate(&buf, "base", page); err != nil {
		t.Fatal(err)
	}
	html = buf.String()
	for _, want := range []string{
		"Anti-fraud scanner for receipts and payment slips (P2P / QR)",
		"Transfer compliance filter (NBKR)",
		"AI Orchestrator and export revenue control (CEO & Export Guard)",
		"Test in Telegram",
		"Open demo in Telegram",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("english studio page missing %s", want)
		}
	}
}

func TestStaticMediaRange(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("abcdefghij"), 100)
	if err := os.WriteFile(filepath.Join(dir, "media", "pitch_en.mp4"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", staticHandler(dir))
	srv := httptest.NewServer(withAccessLog(withSecurityHeaders(mux)))
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/static/media/pitch_en.mp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=4-7")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("status %d, want 206", resp.StatusCode)
	}
	if got := resp.Header.Get("Accept-Ranges"); got != "bytes" {
		t.Fatalf("Accept-Ranges %q", got)
	}
	if got := resp.Header.Get("Content-Type"); got != "video/mp4" {
		t.Fatalf("Content-Type %q", got)
	}
	if got := resp.Header.Get("Content-Range"); got != "bytes 4-7/1000" {
		t.Fatalf("Content-Range %q", got)
	}
	if string(body) != "efgh" {
		t.Fatalf("body %q", body)
	}
}

func TestMediaStreamSurvivesWriteTimeout(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("x"), 256*1024)
	if err := os.WriteFile(filepath.Join(dir, "media", "pitch_ru.mp4"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", staticHandler(dir))
	srv := httptest.NewUnstartedServer(withAccessLog(withSecurityHeaders(mux)))
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/static/media/pitch_ru.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	buf := make([]byte, 1)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest)+1 != len(payload) {
		t.Fatalf("read %d bytes, want %d", len(rest)+1, len(payload))
	}
}
