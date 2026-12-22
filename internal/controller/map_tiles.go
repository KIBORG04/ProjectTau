package controller

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	emptyMapTilesManifest = `{"version":1,"maps":{}}`
	maxMapTileCoord       = 63
)

var (
	mapTileOverviewRe = regexp.MustCompile(`^([a-z0-9_-]+)/([a-z0-9_-]+)/overview\.(webp|png)$`)
	mapTileChunkRe    = regexp.MustCompile(`^([a-z0-9_-]+)/([a-z0-9_-]+)/([1-5])/([0-9]{1,2})_([0-9]{1,2})\.(webp|png)$`)
)

func mapTilesDir() string {
	if dir := strings.TrimSpace(os.Getenv("WRAPPED_MAP_TILES_DIR")); dir != "" {
		return dir
	}
	return filepath.Join("data", "map_tiles")
}

func isAllowedMapTilePath(rel string) (contentType string, ok bool) {
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsAny(rel, "\\\x00") {
		return "", false
	}
	var ext string
	if m := mapTileOverviewRe.FindStringSubmatch(rel); m != nil {
		ext = m[3]
	} else if m := mapTileChunkRe.FindStringSubmatch(rel); m != nil {
		x, errX := strconv.Atoi(m[4])
		y, errY := strconv.Atoi(m[5])
		if errX != nil || errY != nil || x > maxMapTileCoord || y > maxMapTileCoord {
			return "", false
		}
		ext = m[6]
	} else {
		return "", false
	}
	switch ext {
	case "webp":
		return "image/webp", true
	case "png":
		return "image/png", true
	default:
		return "", false
	}
}

func serveContainedFile(ctx *gin.Context, rootDir, rel, contentType, cacheControl string, missingHandler func()) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		missingHandler()
		return
	}
	fullPath := filepath.Join(absRoot, filepath.FromSlash(rel))
	if !strings.HasPrefix(fullPath, absRoot+string(filepath.Separator)) {
		ctx.Status(http.StatusNotFound)
		return
	}

	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		missingHandler()
		return
	}
	realPath, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		missingHandler()
		return
	}
	if !strings.HasPrefix(realPath, realRoot+string(filepath.Separator)) {
		ctx.Status(http.StatusNotFound)
		return
	}

	f, err := os.Open(realPath)
	if err != nil {
		missingHandler()
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		ctx.Status(http.StatusNotFound)
		return
	}

	ctx.Header("Content-Type", contentType)
	ctx.Header("Cache-Control", cacheControl)
	http.ServeContent(ctx.Writer, ctx.Request, info.Name(), info.ModTime(), f)
}

func serveMapTile(ctx *gin.Context) {
	rel := strings.TrimPrefix(ctx.Param("filepath"), "/")
	if rel == "manifest.json" {
		serveContainedFile(
			ctx,
			mapTilesDir(),
			"manifest.json",
			"application/json; charset=utf-8",
			"public, max-age=60",
			func() {
				ctx.Header("Cache-Control", "public, max-age=60")
				ctx.Data(http.StatusOK, "application/json; charset=utf-8", []byte(emptyMapTilesManifest))
			},
		)
		return
	}

	contentType, ok := isAllowedMapTilePath(rel)
	if !ok {
		ctx.Status(http.StatusNotFound)
		return
	}

	serveContainedFile(
		ctx,
		mapTilesDir(),
		rel,
		contentType,
		"public, max-age=31536000, immutable",
		func() {
			ctx.Status(http.StatusNotFound)
		},
	)
}
