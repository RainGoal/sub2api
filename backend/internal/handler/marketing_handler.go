package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/marketing"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

type MarketingHandler struct{ service *marketing.Service }

func NewMarketingHandler(s *marketing.Service) *MarketingHandler { return &MarketingHandler{s} }

func marketingJSON(c *gin.Context, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 5<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		response.ErrorFrom(c, marketing.Invalid("body"))
		return false
	}
	return true
}
func (h *MarketingHandler) Center(c *gin.Context) {
	var scene marketing.Scene
	user, ok := marketingSession(c)
	if !ok || !marketingJSON(c, &scene) {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	result, err := h.service.Center(c.Request.Context(), user, scene)
	marketingResult(c, result, err)
}
func marketingResult(c *gin.Context, result any, err error) {
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}
func marketingID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.ErrorFrom(c, marketing.Invalid("id"))
		return 0, false
	}
	return id, true
}

func (h *MarketingHandler) List(c *gin.Context) {
	p, n := response.ParsePagination(c)
	items, total, err := h.service.List(c.Request.Context(), marketing.Page{Search: strings.TrimSpace(c.Query("search")), Number: p, Size: n}, c.Query("status"))
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, items, total, p, n)
	}
}
func (h *MarketingHandler) Get(c *gin.Context) {
	id, ok := marketingID(c)
	if !ok {
		return
	}
	item, err := h.service.Get(c.Request.Context(), id)
	marketingResult(c, item, err)
}
func (h *MarketingHandler) Create(c *gin.Context) {
	var in marketing.Input
	if !marketingJSON(c, &in) {
		return
	}
	item, err := h.service.Save(c.Request.Context(), marketing.Edit{Input: &in})
	marketingResult(c, item, err)
}
func (h *MarketingHandler) Update(c *gin.Context) {
	var in struct {
		marketing.Input
		Version int64 `json:"version"`
	}
	id, ok := marketingID(c)
	if !ok || !marketingJSON(c, &in) {
		return
	}
	item, err := h.service.Save(c.Request.Context(), marketing.Edit{ID: id, Version: in.Version, Input: &in.Input})
	marketingResult(c, item, err)
}
func (h *MarketingHandler) Status(c *gin.Context) {
	var in struct {
		Version int64  `json:"version"`
		Action  string `json:"action"`
	}
	id, ok := marketingID(c)
	if !ok || !marketingJSON(c, &in) {
		return
	}
	if in.Action == "copy" {
		response.ErrorFrom(c, marketing.Invalid("action"))
		return
	}
	item, err := h.service.Save(c.Request.Context(), marketing.Edit{ID: id, Version: in.Version, Action: in.Action})
	marketingResult(c, item, err)
}
func (h *MarketingHandler) Copy(c *gin.Context) {
	var in struct {
		Version int64  `json:"version"`
		Name    string `json:"name"`
	}
	id, ok := marketingID(c)
	if !ok || !marketingJSON(c, &in) {
		return
	}
	item, err := h.service.Save(c.Request.Context(), marketing.Edit{ID: id, Version: in.Version, Action: "copy", Name: in.Name})
	marketingResult(c, item, err)
}
func (h *MarketingHandler) Stats(c *gin.Context) {
	id, ok := marketingID(c)
	if !ok {
		return
	}
	result, err := h.service.Stats(c.Request.Context(), id, c.Query("from"), c.Query("to"))
	marketingResult(c, result, err)
}
func (h *MarketingHandler) ResolveUsers(c *gin.Context) {
	var in struct {
		Identifiers []string `json:"identifiers"`
	}
	if !marketingJSON(c, &in) {
		return
	}
	result, err := h.service.ResolveUsers(c.Request.Context(), in.Identifiers)
	marketingResult(c, result, err)
}
func (h *MarketingHandler) OptOuts(c *gin.Context) {
	p, n := response.ParsePagination(c)
	items, total, err := h.service.OptOuts(c.Request.Context(), marketing.Page{Search: strings.TrimSpace(c.Query("search")), Number: p, Size: n})
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, items, total, p, n)
	}
}
func (h *MarketingHandler) SetOptOuts(c *gin.Context) {
	var in struct {
		IDs   []int64 `json:"user_ids"`
		Value *bool   `json:"marketing_opt_out"`
	}
	if !marketingJSON(c, &in) {
		return
	}
	if in.Value == nil {
		response.ErrorFrom(c, marketing.Invalid("marketing_opt_out"))
		return
	}
	ids, err := h.service.SetOptOuts(c.Request.Context(), in.IDs, *in.Value)
	in.IDs = ids
	marketingResult(c, in, err)
}
func (h *MarketingHandler) Simulate(c *gin.Context) {
	var in marketing.Simulation
	if !marketingJSON(c, &in) {
		return
	}
	result, err := h.service.Simulate(c.Request.Context(), in)
	marketingResult(c, result, err)
}

func (h *MarketingHandler) Upload(c *gin.Context) {
	const limit = marketing.MaxAssetBytes + 65536
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	if err := c.Request.ParseMultipartForm(limit); err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			response.ErrorFrom(c, marketing.ErrTooLarge)
		} else {
			response.ErrorFrom(c, marketing.ErrImage)
		}
		return
	}
	form := c.Request.MultipartForm
	if len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value) != 0 {
		response.ErrorFrom(c, marketing.ErrImage)
		return
	}
	f, err := form.File["file"][0].Open()
	if response.ErrorFrom(c, err) {
		return
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, marketing.MaxAssetBytes+1))
	if response.ErrorFrom(c, err) {
		return
	}
	a, err := h.service.Upload(c.Request.Context(), data)
	marketingResult(c, a, err)
}

func sendMarketingAsset(c *gin.Context, a marketing.Asset, err error) {
	if response.ErrorFrom(c, err) {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, a.MIME, a.Data)
}
func (h *MarketingHandler) AdminAsset(c *gin.Context) {
	id, ok := marketingID(c)
	if !ok {
		return
	}
	a, err := h.service.AdminAsset(c.Request.Context(), id)
	sendMarketingAsset(c, a, err)
}

func marketingSession(c *gin.Context) (marketing.Session, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authentication required")
		return marketing.Session{}, false
	}
	return marketing.Session{UserID: subject.UserID, SID: c.GetString(middleware.ContextKeySessionID)}, true
}
func (h *MarketingHandler) UserAsset(c *gin.Context) {
	user, ok := marketingSession(c)
	if !ok {
		return
	}
	id, ok := marketingID(c)
	if !ok {
		return
	}
	a, err := h.service.UserAsset(c.Request.Context(), user, id)
	sendMarketingAsset(c, a, err)
}
func (h *MarketingHandler) Resolve(c *gin.Context) {
	var scene marketing.Scene
	user, ok := marketingSession(c)
	if !ok || !marketingJSON(c, &scene) {
		return
	}
	result, err := h.service.Resolve(c.Request.Context(), user, scene)
	marketingResult(c, gin.H{"candidate": result}, err)
}
func (h *MarketingHandler) Claim(c *gin.Context) {
	var in marketing.Claim
	user, ok := marketingSession(c)
	if !ok || !marketingJSON(c, &in) {
		return
	}
	result, err := h.service.Claim(c.Request.Context(), user, in)
	marketingResult(c, result, err)
}
func (h *MarketingHandler) Record(c *gin.Context) {
	var in marketing.Event
	user, ok := marketingSession(c)
	if !ok || !marketingJSON(c, &in) {
		return
	}
	result, err := h.service.Record(c.Request.Context(), user, in)
	marketingResult(c, gin.H{"recorded": result}, err)
}
