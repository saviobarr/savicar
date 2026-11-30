package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	appbackup "savicar-api/internal/application/backup"
	domain "savicar-api/internal/domain/backup"
)

const profileAdmin = 1

type BackupHandler struct {
	svc *appbackup.Service
}

func NewBackupHandler(svc *appbackup.Service) *BackupHandler { return &BackupHandler{svc: svc} }

func (h *BackupHandler) RegisterRoutes(r gin.IRouter) {
	g := r.Group("/backups", adminOnly())
	g.GET("", h.list)
	g.POST("", h.run)
	g.POST("/upload", h.upload)
	g.POST("/restore-upload", h.restoreUpload)
	g.GET("/:name/download", h.download)
	g.POST("/:name/restore", h.restore)
	g.DELETE("/:name", h.remove)
}

func adminOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if contextInt(c, "profile") != profileAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "apenas administradores"})
			return
		}
		c.Next()
	}
}

func backupStatus(err error) int {
	switch {
	case errors.Is(err, domain.ErrInvalidName), errors.Is(err, domain.ErrInvalidArchive):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrBusy):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

// detached keeps long operations running even if the browser tab is closed.
func detached(c *gin.Context) context.Context { return context.WithoutCancel(c.Request.Context()) }

func (h *BackupHandler) list(c *gin.Context) {
	limit := 20
	if n, err := strconv.Atoi(c.Query("history")); err == nil && n > 0 && n <= 200 {
		limit = n
	}
	c.JSON(http.StatusOK, gin.H{
		"settings": h.svc.Settings(),
		"items":    h.svc.List(),
		"history":  h.svc.History(limit),
	})
}

func (h *BackupHandler) run(c *gin.Context) {
	info, err := h.svc.Run(detached(c))
	if err != nil {
		c.JSON(backupStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, info)
}

// upload retries sending the newest backup to the remote copy right now.
func (h *BackupHandler) upload(c *gin.Context) {
	if !h.svc.Settings().Remote {
		c.JSON(http.StatusConflict, gin.H{"error": "envio ao Drive não está configurado neste computador"})
		return
	}
	if err := h.svc.SyncRemote(detached(c), true); err != nil {
		status := backupStatus(err)
		if status == http.StatusInternalServerError {
			status = http.StatusBadGateway
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *BackupHandler) download(c *gin.Context) {
	f, size, err := h.svc.Open(c.Param("name"))
	if err != nil {
		c.JSON(backupStatus(err), gin.H{"error": err.Error()})
		return
	}
	defer f.Close()
	c.DataFromReader(http.StatusOK, size, "application/zip", f, map[string]string{
		"Content-Disposition": `attachment; filename="` + c.Param("name") + `"`,
	})
}

func (h *BackupHandler) restore(c *gin.Context) {
	if err := h.svc.RestoreFile(detached(c), c.Param("name")); err != nil {
		c.JSON(backupStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *BackupHandler) restoreUpload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<30)
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "envie o arquivo no campo \"file\""})
		return
	}
	f, err := fh.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	defer f.Close()
	if err := h.svc.RestoreUpload(detached(c), f); err != nil {
		c.JSON(backupStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *BackupHandler) remove(c *gin.Context) {
	if err := h.svc.Delete(c.Param("name")); err != nil {
		c.JSON(backupStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}
