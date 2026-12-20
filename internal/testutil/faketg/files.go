package faketg

import (
	"net/http"
	"strings"

	"github.com/go-telegram/bot/models"
)

type FileMode int

const (
	FileNormal FileMode = iota
	FileGone
	FileTooBig
	FileUnderstated
	FileRedirect
	FileServerError
)

const fileGoneDesc = "Bad Request: wrong file_id or the file is temporarily unavailable"

type fakeFile struct {
	uniqueID  string
	path      string
	data      []byte
	mode      FileMode
	downloads int
}

func (s *Server) AddFile(fileID, uniqueID string, data []byte) {
	s.withLock(func() {
		if s.files == nil {
			s.files = map[string]*fakeFile{}
		}
		s.files[fileID] = &fakeFile{uniqueID: uniqueID, path: "files/" + uniqueID, data: data}
	})
}

func (s *Server) SetFileMode(fileID string, mode FileMode) {
	s.withLock(func() {
		if f := s.files[fileID]; f != nil {
			f.mode = mode
		}
	})
}

func (s *Server) Downloads(fileID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.files[fileID]; f != nil {
		return f.downloads
	}
	return 0
}

func (s *Server) handleFileLocked(w http.ResponseWriter, method string, params map[string]string) bool {
	if method != "getFile" {
		return false
	}
	f := s.files[params["file_id"]]
	switch {
	case f == nil || f.mode == FileGone:
		writeErr(w, http.StatusBadRequest, fileGoneDesc)
	case f.mode == FileTooBig:
		writeErr(w, http.StatusBadRequest, "Bad Request: file is too big")
	default:
		size := int64(len(f.data))
		if f.mode == FileUnderstated {
			size /= 2
		}
		writeOK(w, models.File{FileID: params["file_id"], FileUniqueID: f.uniqueID, FileSize: size, FilePath: f.path})
	}
	return true
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, rest string) {
	token, path, ok := strings.Cut(rest, "/")
	if !ok || token != Token {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	var hit *fakeFile
	for _, f := range s.files {
		if f.path == path {
			hit = f
			break
		}
	}
	if hit == nil {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	hit.downloads++
	mode, data := hit.mode, hit.data
	s.notifyLocked()
	s.mu.Unlock()
	switch mode {
	case FileRedirect:
		http.Redirect(w, r, "/elsewhere/"+path, http.StatusFound)
	case FileServerError:
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	default:
		_, _ = w.Write(data)
	}
}
