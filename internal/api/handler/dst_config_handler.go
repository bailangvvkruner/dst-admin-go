package handler

import (
	"dst-admin-go/internal/collect"
	"dst-admin-go/internal/pkg/context"
	"dst-admin-go/internal/pkg/response"
	"dst-admin-go/internal/service/archive"
	"dst-admin-go/internal/service/dstConfig"
	"dst-admin-go/internal/service/modhide"
	"encoding/json"
	"log"
	"net/http"
	"runtime"

	"github.com/gin-gonic/gin"
)

type DstConfigHandler struct {
	dstConfig dstConfig.Config
	archive   *archive.PathResolver
	hideMods  *modhide.Service
}

func NewDstConfigHandler(dstConfig dstConfig.Config, archive *archive.PathResolver) *DstConfigHandler {
	return &DstConfigHandler{
		dstConfig: dstConfig,
		archive:   archive,
		hideMods:  modhide.NewService(dstConfig),
	}
}

func (h *DstConfigHandler) RegisterRoute(router *gin.RouterGroup) {
	router.GET("api/dst/config", h.GetDstConfig)
	router.POST("api/dst/config", h.SaveDstConfig)
}

// GetDstConfig 获取房间 dst 配置 swagger 注释
// @Summary 获取房间 dst 配置
// @Description 获取房间 dst 配置
// @Tags dstConfig
// @Accept json
// @Produce json
// @Success 200 {object} response.Response{data=dstConfig.DstConfig}
// @Router /api/game/dst/config [get]
func (h *DstConfigHandler) GetDstConfig(ctx *gin.Context) {

	clusterName := context.GetClusterName(ctx)

	config, err := h.dstConfig.GetDstConfig(clusterName)
	if err != nil {
		ctx.JSON(http.StatusOK, response.Response{
			Code: 500,
			Msg:  "failed to get dst config: " + err.Error(),
			Data: nil,
		})
		return
	}

	ctx.JSON(http.StatusOK, response.Response{
		Code: 200,
		Msg:  "success",
		Data: config,
	})
}

// SaveDstConfig 保存房间 dst 配置 swagger 注释
// @Summary 保存房间 dst 配置
// @Description 保存房间 dst 配置
// @Tags dstConfig
// @Accept json
// @Produce json
// @Param config body dstConfig.DstConfig true "dst 配置"
// @Success 200 {object} response.Response
// @Router /api/game/dst/config [post]
func (h *DstConfigHandler) SaveDstConfig(ctx *gin.Context) {
	rawBody, err := ctx.GetRawData()
	if err != nil {
		ctx.JSON(400, gin.H{"error": "Invalid request body"})
		return
	}
	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &rawFields); err != nil {
		ctx.JSON(400, gin.H{"error": "Invalid request body"})
		return
	}
	mode := ""
	if raw, ok := rawFields["hide_mods"]; ok {
		var modeStr string
		if err := json.Unmarshal(raw, &modeStr); err == nil {
			normalized, valid := dstConfig.NormalizeHideModsMode(modeStr)
			if !valid {
				ctx.JSON(http.StatusBadRequest, response.Response{Code: 400, Msg: "不支持的隐藏模组模式"})
				return
			}
			mode = normalized
		} else {
			var legacyBool bool
			if err := json.Unmarshal(raw, &legacyBool); err != nil {
				ctx.JSON(http.StatusBadRequest, response.Response{Code: 400, Msg: "不支持的隐藏模组模式"})
				return
			}
			// 兼容旧版布尔字段：true=旧的自动检测行为，false=不隐藏。
			if legacyBool {
				mode = dstConfig.HideModsAuto
			} else {
				mode = dstConfig.HideModsOff
			}
		}
		delete(rawFields, "hide_mods")
	}
	config := dstConfig.DstConfig{}
	rest, err := json.Marshal(rawFields)
	if err != nil {
		ctx.JSON(400, gin.H{"error": "Invalid request body"})
		return
	}
	if err := json.Unmarshal(rest, &config); err != nil {
		ctx.JSON(400, gin.H{"error": "Invalid request body"})
		return
	}
	if mode == "" {
		// 旧前端/脚本可能不发送 hide_mods；未提供时保留原模式，避免意外改变隐藏行为。
		if oldConfig, oldErr := h.dstConfig.GetDstConfig(context.GetClusterName(ctx)); oldErr == nil {
			config.Hide_mods = oldConfig.Hide_mods
		} else {
			config.Hide_mods = dstConfig.HideModsAuto
		}
	} else {
		config.Hide_mods = mode
	}
	if !dstConfig.IsSupportedBin(config.Bin) {
		ctx.JSON(http.StatusBadRequest, response.Response{Code: 400, Msg: "不支持的 bin 启动模式"})
		return
	}
	if dstConfig.IsLuaJIT(config.Bin) && runtime.GOOS != "linux" {
		ctx.JSON(http.StatusBadRequest, response.Response{Code: 400, Msg: "LuaJIT 启动模式仅支持 Linux"})
		return
	}
	if dstConfig.PerformancePatchEnabled(config.Bin) && (runtime.GOOS != "linux" || runtime.GOARCH != "amd64") {
		ctx.JSON(http.StatusBadRequest, response.Response{Code: 400, Msg: "性能补丁启动模式仅支持 Linux x86-64"})
		return
	}
	err = h.dstConfig.SaveDstConfig(context.GetClusterName(ctx), config)
	if err != nil {
		ctx.JSON(http.StatusOK, response.Response{
			Code: 500,
			Msg:  "failed to save dst config: " + err.Error(),
			Data: nil,
		})
		return
	}
	clusterPath := h.archive.ClusterPath(config.Cluster)
	collect.Collector.ReCollect(clusterPath, config.Cluster)
	if h.hideMods != nil {
		if result, hideErr := h.hideMods.Hide(context.GetClusterName(ctx)); hideErr != nil {
			log.Printf("保存设置后应用模组隐藏模式失败: %v", hideErr)
		} else {
			switch {
			case result.Mode == dstConfig.HideModsOff && len(result.Shown) > 0:
				log.Printf("保存设置后取消隐藏模组完成: %d 个文件", len(result.Shown))
			case result.Mode != dstConfig.HideModsOff && len(result.Hidden) > 0:
				log.Printf("保存设置后自动隐藏模组完成: %d 个文件", len(result.Hidden))
			}
			if len(result.Errors) > 0 {
				log.Printf("保存设置后应用模组隐藏模式部分失败: %v", result.Errors)
			}
		}
	}
	ctx.JSON(http.StatusOK, response.Response{
		Code: 200,
		Msg:  "DstConfig saved successfully",
		Data: nil,
	})
}
