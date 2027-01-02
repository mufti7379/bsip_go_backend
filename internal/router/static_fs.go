package router

import (
	"net/http"
	"os"
)

// noDirListingFileSystem wraps http.Dir and refuses directory listings (returns os.ErrNotExist
// so Gin serves 404 instead of an HTML file index).
type noDirListingFileSystem struct {
	fs http.FileSystem
}

func noDirListingFS(dir string) http.FileSystem {
	return noDirListingFileSystem{fs: http.Dir(dir)}
}

func (n noDirListingFileSystem) Open(name string) (http.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	stat, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if stat.IsDir() {
		_ = f.Close()
		return nil, os.ErrNotExist
	}
	return f, nil
}
