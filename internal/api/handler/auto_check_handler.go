package handler

import (
	"dst-admin-go/internal/model"
	"dst-admin-go/internal/pkg/context"
	"dst-admin-go/internal/pkg/response"
	"dst-admin-go/internal/service/autoCheck"
	"net/http"

	"github.com/gin-gonic/gin"
)

type AutoCheckHandler struct {
	service *autoCheck.Service
}

func NewAutoCheckHandler(service *autoCheck.Service) *AutoCheckHandler {
	return &AutoCheckHandler{service: service}
}

func (h *AutoCheckHandler) RegisterRoute(router *gin.RouterGroup) {
	group := router.Group("/api/auto/check2")
	group.GET("", h.List)
	group.POST("", h.Save)
}

func (h *AutoCheckHandler) List(ctx *gin.Context) {
	clusterName := context.GetClusterName(ctx)
	checkType := ctx.Query("checkType")
	items, err := h.service.List(clusterName, checkType)
	if err != nil {
		ctx.JSON(http.StatusOK, response.Response{Code: 500, Msg: "获取自动维护配置失败: " + err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, response.Response{Code: 200, Msg: "success", Data: items})
}

func (h *AutoCheckHandler) Save(ctx *gin.Context) {
	var input model.AutoCheck
	if err := ctx.ShouldBindJSON(&input); err != nil {
		ctx.JSON(http.StatusBadRequest, response.Response{Code: 400, Msg: "参数错误: " + err.Error()})
		return
	}
	if clusterName := context.GetClusterName(ctx); clusterName != "" && input.ClusterName == "" {
		input.ClusterName = clusterName
	}
	saved, err := h.service.Save(input)
	if err != nil {
		ctx.JSON(http.StatusOK, response.Response{Code: 500, Msg: "保存自动维护配置失败: " + err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, response.Response{Code: 200, Msg: "success", Data: saved})
}
