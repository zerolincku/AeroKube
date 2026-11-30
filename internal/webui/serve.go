// Package webui 提供可选的内嵌前端静态资源托管能力。
package webui

import (
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// RegisterRoutes 注册内嵌 Web UI 路由。
// 返回值 enabled 表示当前二进制是否包含内嵌前端资源。
func RegisterRoutes(r *gin.Engine) (enabled bool, err error) {
	if r == nil {
		return false, nil
	}

	distFS, ok, err := embeddedFileSystem()
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	if !isRegularFile(distFS, "index.html") {
		return false, fmt.Errorf("embedded web ui is enabled but dist/index.html is missing")
	}

	r.NoRoute(func(c *gin.Context) {
		reqPath := c.Request.URL.Path

		// API 路径保持后端统一错误语义，不走 SPA fallback。
		if strings.HasPrefix(reqPath, "/api/") {
			response.Error(c, response.NotFound("接口不存在"))
			return
		}

		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Status(http.StatusNotFound)
			return
		}

		assetPath := normalizeAssetPath(reqPath)
		if assetPath != "index.html" && isRegularFile(distFS, assetPath) {
			serveEmbeddedFile(c, distFS, assetPath)
			return
		}
		if assetPath != "index.html" && !shouldSPAFallback(assetPath) {
			c.Status(http.StatusNotFound)
			return
		}

		serveEmbeddedFile(c, distFS, "index.html")
	})

	return true, nil
}

func normalizeAssetPath(rawPath string) string {
	cleanPath := path.Clean("/" + strings.TrimSpace(rawPath))
	assetPath := strings.TrimPrefix(cleanPath, "/")
	if assetPath == "" || assetPath == "." {
		return "index.html"
	}
	return assetPath
}

func isRegularFile(fsys fs.FS, filename string) bool {
	stat, err := fs.Stat(fsys, filename)
	if err != nil {
		return false
	}
	return !stat.IsDir()
}

func shouldSPAFallback(assetPath string) bool {
	return path.Ext(assetPath) == ""
}

func serveEmbeddedFile(c *gin.Context, fsys fs.FS, filename string) {
	content, err := fs.ReadFile(fsys, filename)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}

	contentType := mime.TypeByExtension(path.Ext(filename))
	if contentType == "" {
		contentType = http.DetectContentType(content)
	}

	c.Header("Content-Type", contentType)
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	c.Data(http.StatusOK, contentType, content)
}
