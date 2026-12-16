package handler

import (
	"dst-admin-go/internal/pkg/context"
	"dst-admin-go/internal/pkg/response"
	"dst-admin-go/internal/service/luajit"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

type LuaJITHandler struct {
	service *luajit.Service
}

func NewLuaJITHandler(service *luajit.Service) *LuaJITHandler {
	return &LuaJITHandler{service: service}
}

func (h *LuaJITHandler) RegisterRoute(router *gin.RouterGroup) {
	router.GET("/api/dst/luajit/status", h.Status)
	router.POST("/api/dst/luajit/install", h.Install)
}

func (h *LuaJITHandler) Status(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	data, err := h.service.Status(context.GetClusterName(c))
	if err != nil {
		c.JSON(http.StatusOK, response.Response{Code: 500, Msg: err.Error()})
		return
	}
	c.JSON(http.StatusOK, response.Response{Code: 200, Msg: "success", Data: data})
}

func (h *LuaJITHandler) Install(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024)
	var opts luajit.InstallOptions
	if err := c.ShouldBindJSON(&opts); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, response.Response{Code: 400, Msg: "Invalid request body"})
		return
	}
	if opts.Hide == nil {
		hide := true
		opts.Hide = &hide
	}
	if opts.Selftest == nil {
		selftest := true
		opts.Selftest = &selftest
	}
	result, err := h.service.Install(context.GetClusterName(c), opts)
	if err != nil {
		c.JSON(http.StatusOK, response.Response{Code: 500, Msg: err.Error(), Data: result})
		return
	}
	c.JSON(http.StatusOK, response.Response{Code: 200, Msg: "LuaJIT 安装完成", Data: result})
}
