package api

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/media"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/gabrielegaetanofronze/arecibo/internal/timeline"
	"github.com/go-chi/chi/v5"
)

type apiMessage struct {
	store.Message
	Attachments []connector.Attachment `json:"Attachments"`
	Reactions   []connector.Reaction   `json:"Reactions"`
}

func decorateMessage(m store.Message) apiMessage {
	out := apiMessage{Message: m, Attachments: []connector.Attachment{}, Reactions: []connector.Reaction{}}
	if m.AttachmentsJSON != "" && m.AttachmentsJSON != "[]" {
		_ = json.Unmarshal([]byte(m.AttachmentsJSON), &out.Attachments)
		if out.Attachments == nil {
			out.Attachments = []connector.Attachment{}
		}
	}
	if m.ReactionsJSON != "" && m.ReactionsJSON != "[]" {
		_ = json.Unmarshal([]byte(m.ReactionsJSON), &out.Reactions)
		if out.Reactions == nil {
			out.Reactions = []connector.Reaction{}
		}
	}
	return out
}

func decorateMessages(msgs []store.Message) []apiMessage {
	out := make([]apiMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, decorateMessage(m))
	}
	return out
}

func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRequest(r) {
		writeErr(w, 403, "media is only available on localhost")
		return
	}
	if s.Media == nil {
		writeErr(w, 404, "media not configured")
		return
	}
	id := chi.URLParam(r, "id")
	meta, f, err := s.Media.Open(r.Context(), id)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	defer f.Close()
	if meta.MIME != "" {
		w.Header().Set("Content-Type", meta.MIME)
	}
	if meta.Filename != "" {
		w.Header().Set("Content-Disposition", `inline; filename="`+strings.ReplaceAll(meta.Filename, `"`, "")+`"`)
	}
	w.Header().Set("Cache-Control", "private")
	http.ServeContent(w, r, meta.Filename, meta.CreatedAt, f)
}

func isLoopbackRequest(r *http.Request) bool {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func parseSendRequest(r *http.Request) (timeline.SendRequest, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(media.MaxBytes + (1 << 20)); err != nil {
			return timeline.SendRequest{}, err
		}
		req := timeline.SendRequest{
			Text:    strings.TrimSpace(r.FormValue("text")),
			Network: strings.TrimSpace(r.FormValue("network")),
			ReplyTo: strings.TrimSpace(r.FormValue("replyTo")),
		}
		file, hdr, err := r.FormFile("file")
		if err == http.ErrMissingFile {
			return req, nil
		}
		if err != nil {
			return timeline.SendRequest{}, err
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, media.MaxBytes+1))
		if err != nil {
			return timeline.SendRequest{}, err
		}
		if len(data) > media.MaxBytes {
			return timeline.SendRequest{}, errMediaTooLarge
		}
		req.File = data
		req.Filename = hdr.Filename
		req.MIME = hdr.Header.Get("Content-Type")
		if req.MIME == "" {
			req.MIME = "application/octet-stream"
		}
		return req, nil
	}
	var req timeline.SendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return timeline.SendRequest{}, err
	}
	return req, nil
}

var errMediaTooLarge = errString("media exceeds 25 MB limit")

type errString string

func (e errString) Error() string { return string(e) }
