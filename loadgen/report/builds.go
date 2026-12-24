package report

// Build is one image build of a server (AC23).
type Build struct {
	Lang         string
	BuiltAt      string
	Commit       string
	Dirty        bool
	BuildSeconds float64
	ImageBytes   int64
	Engine       string
	OS           string
	Arch         string
	CPUCount     int
}

// NewBuild fills a Build with the git state and the host, the same way as a run does (CaptureEnv).
func NewBuild(lang, builtAt, engine string) Build {
	env := CaptureEnv("", builtAt, nil)
	return Build{
		Lang: lang, BuiltAt: builtAt, Commit: env.Commit, Dirty: env.Dirty, Engine: engine,
		OS: env.OS, Arch: env.Arch, CPUCount: env.CPUCount,
	}
}

// SaveBuild adds one build to the report database.
func SaveBuild(dbPath string, build Build) error {
	database, err := openPrepared(dbPath)
	if err != nil {
		return err
	}
	defer database.Close()
	_, err = database.Exec(
		`INSERT INTO builds (lang, built_at, commit_hash, is_dirty, build_seconds, image_bytes, engine, os, arch, cpu_count)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		build.Lang, build.BuiltAt, build.Commit, build.Dirty, build.BuildSeconds, build.ImageBytes, build.Engine,
		build.OS, build.Arch, build.CPUCount)
	return err
}
