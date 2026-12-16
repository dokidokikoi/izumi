package config

// ComicConfig 是漫画扫描/封面生成配置。
type ComicConfig struct {
	Cover ComicCoverConfig `mapstructure:"cover"`
	Scan  ComicScanConfig  `mapstructure:"scan"`
}

type ComicCoverConfig struct {
	MaxWidth    int `mapstructure:"max_width"`
	JPEGQuality int `mapstructure:"jpeg_quality"`
}

type ComicScanConfig struct {
	Concurrency int `mapstructure:"concurrency"`
}

const (
	defaultComicCoverMaxWidth    = 800
	defaultComicCoverJPEGQuality = 85
	defaultComicScanConcurrency  = 2

	minComicCoverMaxWidth   = 64
	maxComicCoverMaxWidth   = 4096
	minComicJPEGQuality     = 1
	maxComicJPEGQuality     = 100
	minComicScanConcurrency = 1
	maxComicScanConcurrency = 16
)

func DefaultComicConfig() ComicConfig {
	return ComicConfig{
		Cover: ComicCoverConfig{
			MaxWidth:    defaultComicCoverMaxWidth,
			JPEGQuality: defaultComicCoverJPEGQuality,
		},
		Scan: ComicScanConfig{Concurrency: defaultComicScanConcurrency},
	}
}

// GetComicConfig 返回合并默认值并做范围钳制后的漫画配置。
func GetComicConfig() ComicConfig {
	def := DefaultComicConfig()
	if configIns == nil {
		return def
	}
	c := configIns.ComicConfig
	if c.Cover.MaxWidth == 0 {
		c.Cover.MaxWidth = def.Cover.MaxWidth
	}
	if c.Cover.JPEGQuality == 0 {
		c.Cover.JPEGQuality = def.Cover.JPEGQuality
	}
	if c.Scan.Concurrency == 0 {
		c.Scan.Concurrency = def.Scan.Concurrency
	}
	if c.Cover.MaxWidth < minComicCoverMaxWidth {
		c.Cover.MaxWidth = minComicCoverMaxWidth
	}
	if c.Cover.MaxWidth > maxComicCoverMaxWidth {
		c.Cover.MaxWidth = maxComicCoverMaxWidth
	}
	if c.Cover.JPEGQuality < minComicJPEGQuality {
		c.Cover.JPEGQuality = minComicJPEGQuality
	}
	if c.Cover.JPEGQuality > maxComicJPEGQuality {
		c.Cover.JPEGQuality = maxComicJPEGQuality
	}
	if c.Scan.Concurrency < minComicScanConcurrency {
		c.Scan.Concurrency = minComicScanConcurrency
	}
	if c.Scan.Concurrency > maxComicScanConcurrency {
		c.Scan.Concurrency = maxComicScanConcurrency
	}
	return c
}
