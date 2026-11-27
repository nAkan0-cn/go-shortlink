//开始时间 2026.11.27.19:56
//结束时间 2026.11.27.21:10

package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/nAkan0-cn/go-shortlink/internal/service"
)

type Handler struct {
	svc *service.LinkService
}
type errorResponse struct {
	Error string `json:"error"`
}
type healthResponse struct {
	Status string `json:"status"`
}
type createRequest struct {
	Code string `json:"code"`
	URL  string `json:"url"`
}
type createResponse struct {
	Code string `json:"code"`
	ID   int64  `json:"id"`
}
type shortenRequest struct {
	URL string `json:"url"`
}
type shortenResponse struct {
	Code string `json:"code"`
	ID   int64  `json:"id"`
}

func writeJSON(w http.ResponseWriter, status int, data any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(data)
}
func writeError(w http.ResponseWriter, status int, code string) error {
	return writeJSON(w, status, errorResponse{Error: code})
}
func (h *Handler) health(w http.ResponseWriter, r *http.Request) {

	hR := healthResponse{Status: "ok"}
	err := writeJSON(w, http.StatusOK, hR)
	if err != nil {
		fmt.Println(err)
	}
	return
}
func (h *Handler) createLink(w http.ResponseWriter, r *http.Request) {
	cRq := createRequest{}
	err := json.NewDecoder(r.Body).Decode(&cRq)
	if err != nil {
		err1 := writeError(w, http.StatusBadRequest, "invalid_json")
		if err1 != nil {
			fmt.Println(err1)
		}
		return
	}

	link, err1 := h.svc.Create(r.Context(), cRq.Code, cRq.URL)

	if errors.Is(err1, service.ErrEmptyField) {
		err2 := writeError(w, http.StatusBadRequest, "empty_field")
		if err2 != nil {
			fmt.Println(err2)
		}
		return
	}
	if errors.Is(err1, service.ErrCodeExists) {
		err2 := writeError(w, http.StatusConflict, "code_exists")
		if err2 != nil {
			fmt.Println(err2)
		}
		return
	}
	if err1 != nil {
		log.Println(err1)
		err2 := writeError(w, http.StatusInternalServerError, "internal_error")
		if err2 != nil {
			fmt.Println(err2)
		}
		return
	}

	cR := createResponse{Code: link.Code, ID: link.ID}
	err2 := writeJSON(w, http.StatusCreated, cR)
	if err2 != nil {
		fmt.Println(err2)
	}
	return
}
func (h *Handler) redirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	url, err := h.svc.Resolve(r.Context(), code)

	if errors.Is(err, service.ErrNotFound) {
		err1 := writeError(w, http.StatusNotFound, "not_found")
		if err1 != nil {
			fmt.Println(err1)
		}
		return
	}

	if err != nil {
		log.Println(err)
		err1 := writeError(w, http.StatusInternalServerError, "internal_error")
		if err1 != nil {
			fmt.Println(err1)
		}
		return
	}
	w.Header().Set("Location", url)
	w.WriteHeader(http.StatusFound)
}
func (h *Handler) shorten(w http.ResponseWriter, r *http.Request) {
	sRq := shortenRequest{}
	err := json.NewDecoder(r.Body).Decode(&sRq)
	if err != nil {
		err1 := writeError(w, http.StatusBadRequest, "invalid_json")
		if err1 != nil {
			fmt.Println(err1)
		}
		return
	}

	link, err1 := h.svc.Shorten(r.Context(), sRq.URL)
	if errors.Is(err1, service.ErrEmptyURL) {
		err2 := writeError(w, http.StatusBadRequest, "empty_url")
		if err2 != nil {
			fmt.Println(err2)
		}
		return
	}

	if err1 != nil {
		log.Println(err1)
		err2 := writeError(w, http.StatusInternalServerError, "internal_error")
		if err2 != nil {
			fmt.Println(err2)
		}
		return
	}

	sR := shortenResponse{Code: link.Code, ID: link.ID}
	err2 := writeJSON(w, http.StatusCreated, sR)
	if err2 != nil {
		fmt.Println(err2)
	}
	return
}

func New(svc *service.LinkService) *Handler {
	res := &Handler{svc: svc}
	return res
}
func (h *Handler) Routes() *http.ServeMux {
	mx := http.NewServeMux()
	mx.HandleFunc("GET /health", h.health)
	mx.HandleFunc("POST /links", h.createLink)
	mx.HandleFunc("GET /s/{code}", h.redirect)
	mx.HandleFunc("POST /shorten", h.shorten)
	return mx
}
