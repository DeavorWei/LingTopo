package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestPortPanelZipExportMultipartAndJSONCompatibility(t *testing.T) {
	env := setupTestServer(t, 1024*1024)
	defer env.cleanup()

	var project model.ProjectRegistry
	if status := env.doJSON(http.MethodPost, "/api/v1/projects", map[string]string{"name": "端口面板并发打包"}, &project); status != http.StatusOK {
		t.Fatalf("create project: %d", status)
	}

	var pngBuffer bytes.Buffer
	if err := png.Encode(&pngBuffer, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuffer.Bytes()
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="640" height="200"></svg>`)

	t.Run("multipart binary upload preserves order, deduplicates names, sanitizes traversal, and records history", func(t *testing.T) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		if err := mw.WriteField("zip_name", "A1机房_端口图"); err != nil {
			t.Fatal(err)
		}
		parts := []struct {
			filename string
			data     []byte
		}{
			{filename: "../../SW-CORE-01.png", data: pngBytes},
			{filename: "SW-CORE-01.png", data: pngBytes},
			{filename: "SW-CORE-01_管理口.svg", data: svgBytes},
		}
		for _, p := range parts {
			fw, err := mw.CreateFormFile("files", p.filename)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fw.Write(p.data); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}

		req, err := http.NewRequest(
			http.MethodPost,
			fmt.Sprintf("%s/api/v1/projects/%s/export/port-panels/zip", env.server.URL, project.ID),
			&body,
		)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("X-LingTopo-Client", "1")

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		rawZip, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("multipart export status=%d body=%s", resp.StatusCode, rawZip)
		}
		if !strings.Contains(resp.Header.Get("Content-Disposition"), "A1") {
			t.Fatalf("unexpected Content-Disposition: %q", resp.Header.Get("Content-Disposition"))
		}

		zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
		if err != nil {
			t.Fatalf("open zip: %v", err)
		}
		if len(zr.File) != 3 {
			t.Fatalf("expected 3 zip files, got %d", len(zr.File))
		}
		want := []string{"SW-CORE-01.png", "SW-CORE-01_2.png", "SW-CORE-01_管理口.svg"}
		for i, f := range zr.File {
			if strings.Contains(f.Name, "..") || filepath.Base(f.Name) != f.Name {
				t.Fatalf("unsafe zip entry name: %q", f.Name)
			}
			if f.Name != want[i] {
				t.Fatalf("entry[%d] = %q, want %q", i, f.Name, want[i])
			}
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			gotBytes, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotBytes, parts[i].data) {
				t.Fatalf("entry[%d] content mismatch", i)
			}
		}

		var history []model.ExportHistoryItem
		if status := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/projects/%s/exports/history", project.ID), nil, &history); status != http.StatusOK {
			t.Fatalf("list history: %d", status)
		}
		if len(history) == 0 || history[0].Kind != "port_panels_zip" {
			t.Fatalf("expected port_panels_zip history, got %+v", history)
		}
	})

	t.Run("multipart rejects spoofed PNG payload and unsupported extension", func(t *testing.T) {
		cases := []struct {
			name     string
			filename string
			data     []byte
		}{
			{name: "spoofed png", filename: "fake.png", data: []byte("plain text not png")},
			{name: "truncated png", filename: "truncated.png", data: []byte("\x89PNG\r\n\x1a\n")},
			{name: "unsupported ext", filename: "bad.exe", data: pngBytes},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var body bytes.Buffer
				mw := multipart.NewWriter(&body)
				fw, err := mw.CreateFormFile("files", tc.filename)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := fw.Write(tc.data); err != nil {
					t.Fatal(err)
				}
				if err := mw.Close(); err != nil {
					t.Fatal(err)
				}
				req, err := http.NewRequest(
					http.MethodPost,
					fmt.Sprintf("%s/api/v1/projects/%s/export/port-panels/zip", env.server.URL, project.ID),
					&body,
				)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", mw.FormDataContentType())
				req.Header.Set("X-LingTopo-Client", "1")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusBadRequest {
					t.Fatalf("%s status=%d, want 400", tc.name, resp.StatusCode)
				}
			})
		}
	})

	t.Run("legacy JSON Base64 endpoint remains backwards compatible", func(t *testing.T) {
		payload, err := json.Marshal(map[string]any{
			"files": []map[string]string{
				{
					"filename":       "LEGACY-SW.png",
					"content_base64": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(
			http.MethodPost,
			fmt.Sprintf("%s/api/v1/projects/%s/export/port-panels/zip", env.server.URL, project.ID),
			bytes.NewReader(payload),
		)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-LingTopo-Client", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		rawZip, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("legacy json export status=%d body=%s", resp.StatusCode, rawZip)
		}
		zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
		if err != nil || len(zr.File) != 1 || zr.File[0].Name != "LEGACY-SW.png" {
			t.Fatalf("unexpected legacy zip: err=%v files=%d", err, len(zr.File))
		}
	})
}
