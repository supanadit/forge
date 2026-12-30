package domain

// CacheRef identifies a step cache entry within a cache root directory.
type CacheRef struct {
	Dir     string
	Project string
	Name    string
	Key     string
}

// CacheEntry is the persisted metadata for a cached step.
type CacheEntry struct {
	Name      string            `json:"name"`
	Key       string            `json:"key"`
	Status    string            `json:"status"`
	SourceDir string            `json:"source_dir,omitempty"`
	Prefix    string            `json:"prefix,omitempty"`
	Deps      map[string]string `json:"deps,omitempty"`
	Outputs   []string          `json:"outputs,omitempty"`
}
