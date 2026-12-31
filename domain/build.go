package domain

// BuildStrategy enumerates the supported source build strategies.
type BuildStrategy string

const (
	// BuildStrategyConfigure uses ./configure && make (autotools).
	BuildStrategyConfigure BuildStrategy = "configure"
	// BuildStrategyAutogen uses autoreconf -fi && ./configure && make.
	BuildStrategyAutogen BuildStrategy = "autogen"
	// BuildStrategyCMake uses cmake && make.
	BuildStrategyCMake BuildStrategy = "cmake"
	// BuildStrategyMeson uses meson setup && ninja.
	BuildStrategyMeson BuildStrategy = "meson"
	// BuildStrategyMake uses make && make install directly.
	BuildStrategyMake BuildStrategy = "make"
	// BuildStrategyDetect auto-detects the strategy from the source tree.
	BuildStrategyDetect BuildStrategy = "detect"
	// BuildStrategyNone skips the build and install phases; the component's
	// before/after ops do the work (e.g. Ruby gems, pip installs).
	BuildStrategyNone BuildStrategy = "none"
)

// BuildSpec describes how to compile a source tree.
type BuildSpec struct {
	Strategy        BuildStrategy
	ConfigureScript string
	BuildTarget     string
	Prefix          string
	Flags           []string
	Env             map[string]string
	MakeFlags       []string
	Jobs            int
	InstallTarget   string
	Verbose         bool
}

// CompileRequest carries all inputs needed to compile a source tree.
type CompileRequest struct {
	Spec      BuildSpec
	SourceDir string
	Env       []string
}

// CompileResult returns the build directory and resolved strategy from a build.
type CompileResult struct {
	BuildDir string
	Strategy BuildStrategy
}

// InstallRequest carries all inputs needed to install a built source tree.
type InstallRequest struct {
	BuildDir string
	DestDir  string
	Spec     BuildSpec
	Env      []string
	Verbose  bool
}
