package handler

import (
	"dst-admin-go/internal/pkg/context"
	"dst-admin-go/internal/pkg/response"
	"dst-admin-go/internal/service/tmi"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type TmiHandler struct {
	service *tmi.Service
}

func NewTmiHandler(service *tmi.Service) *TmiHandler {
	return &TmiHandler{service: service}
}

func (h *TmiHandler) RegisterRoute(router *gin.RouterGroup) {
	group := router.Group("/api/tmi")
	{
		group.GET("/meta", h.Meta)
		group.GET("/search", h.Search)
		group.POST("/refresh", h.Refresh)
		group.POST("/execute", h.Execute)
		group.GET("/icon/:prefab", h.Icon)
		group.GET("/automation", h.ListAutomation)
		group.POST("/automation", h.CreateAutomation)
		group.PUT("/automation/:id", h.UpdateAutomation)
		group.DELETE("/automation/:id", h.DeleteAutomation)
		group.POST("/automation/:id/run", h.RunAutomation)
		group.POST("/automation/:id/toggle", h.ToggleAutomation)
	}
}

func (h *TmiHandler) Meta(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	data, err := h.service.Meta(clusterName)
	if err != nil {
		response.FailWithMessage("获取 TMI 目录失败: "+err.Error(), ctx)
		return
	}
	response.OkWithData(data, ctx)
}

func (h *TmiHandler) Search(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("pageSize", "60"))
	enabledRaw := strings.ToLower(strings.TrimSpace(ctx.Query("enabled")))
	onlyEnabled := enabledRaw == "true" || enabledRaw == "1" || enabledRaw == "yes"
	modID := ctx.Query("mod")
	if modID == "" {
		modID = ctx.Query("modId")
	}
	data, err := h.service.Search(clusterName, tmi.SearchQuery{
		Keyword:    ctx.Query("keyword"),
		Category:   ctx.DefaultQuery("category", "all"),
		ModID:      modID,
		OnlyEnable: onlyEnabled,
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		response.FailWithMessage("搜索 TMI 物品失败: "+err.Error(), ctx)
		return
	}
	response.OkWithData(data, ctx)
}

func (h *TmiHandler) Refresh(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	if err := h.service.RefreshCatalog(clusterName); err != nil {
		response.FailWithMessage("刷新 TMI 目录失败: "+err.Error(), ctx)
		return
	}
	data, err := h.service.Meta(clusterName)
	if err != nil {
		response.FailWithMessage("读取 TMI 目录失败: "+err.Error(), ctx)
		return
	}
	response.OkWithData(data, ctx)
}

func (h *TmiHandler) Execute(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	var req tmi.CommandRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.FailWithMessage("请求参数错误: "+err.Error(), ctx)
		return
	}
	if !validateLevelName(ctx, req.LevelName) {
		return
	}
	if err := h.service.Execute(clusterName, req); err != nil {
		response.FailWithMessage("执行失败: "+err.Error(), ctx)
		return
	}
	response.OkWithMessage("success", ctx)
}

func (h *TmiHandler) Icon(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	path, err := h.service.IconFile(clusterName, ctx.Param("prefab"))
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "icon not found"})
		return
	}
	ctx.Header("Cache-Control", "public, max-age=86400")
	ctx.Header("Content-Type", "image/png")
	ctx.File(path)
}

func (h *TmiHandler) ListAutomation(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	data, err := h.service.ListAutomations(clusterName)
	if err != nil {
		response.FailWithMessage("获取自动化任务失败: "+err.Error(), ctx)
		return
	}
	response.OkWithData(data, ctx)
}

func (h *TmiHandler) CreateAutomation(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	var input tmi.AutomationInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		response.FailWithMessage("请求参数错误: "+err.Error(), ctx)
		return
	}
	if !validateLevelName(ctx, input.LevelName) {
		return
	}
	task, err := h.service.CreateAutomation(clusterName, input)
	if err != nil {
		response.FailWithMessage("创建自动化任务失败: "+err.Error(), ctx)
		return
	}
	response.OkWithData(task, ctx)
}

func (h *TmiHandler) UpdateAutomation(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	id, ok := parseAutomationID(ctx)
	if !ok {
		return
	}
	var input tmi.AutomationInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		response.FailWithMessage("请求参数错误: "+err.Error(), ctx)
		return
	}
	if !validateLevelName(ctx, input.LevelName) {
		return
	}
	task, err := h.service.UpdateAutomation(clusterName, id, input)
	if err != nil {
		response.FailWithMessage("更新自动化任务失败: "+err.Error(), ctx)
		return
	}
	response.OkWithData(task, ctx)
}

func (h *TmiHandler) DeleteAutomation(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	id, ok := parseAutomationID(ctx)
	if !ok {
		return
	}
	if err := h.service.DeleteAutomation(clusterName, id); err != nil {
		response.FailWithMessage("删除自动化任务失败: "+err.Error(), ctx)
		return
	}
	response.OkWithMessage("success", ctx)
}

func (h *TmiHandler) RunAutomation(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	id, ok := parseAutomationID(ctx)
	if !ok {
		return
	}
	if err := h.service.RunAutomationNow(clusterName, id); err != nil {
		response.FailWithMessage("执行自动化任务失败: "+err.Error(), ctx)
		return
	}
	response.OkWithMessage("success", ctx)
}

func (h *TmiHandler) ToggleAutomation(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	id, ok := parseAutomationID(ctx)
	if !ok {
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		response.FailWithMessage("请求参数错误: "+err.Error(), ctx)
		return
	}
	task, err := h.service.SetAutomationEnabled(clusterName, id, body.Enabled)
	if err != nil {
		response.FailWithMessage("更新自动化任务失败: "+err.Error(), ctx)
		return
	}
	response.OkWithData(task, ctx)
}

func parseAutomationID(ctx *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || v == 0 {
		response.FailWithMessage("无效的任务 ID", ctx)
		return 0, false
	}
	return uint(v), true
}
