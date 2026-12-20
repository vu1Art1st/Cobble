//go:build windows

package agent

import (
	"os"
	"sync"
)

// Non-Unix fallback: in-process serialization only (Cobble's supported
// runtime is Linux; this keeps cross-compilation working).
var researchFallbackMu sync.Mutex

func researchTryFileLock(*os.File) (bool, error) {
	researchFallbackMu.Lock()
	return true, nil
}

func researchUnlockFile(*os.File) { researchFallbackMu.Unlock() }

func researchTransientFileError(error) bool { return false }
