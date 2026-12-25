package constant

const (
	PROJECT_NAME    = "izumi"
	PROJECT_VERSION = 1.0
)

const (
	TOPIC_SCRAPER   = "scraper"
	TOPIC_INFO_FILE = "info_file"
	TOPIC_COMIC     = "comic"
	TOPIC_BOOK      = "book"
)

const (
	EVENT_SCRAPER_SEARCH       = "search"
	EVENT_SCRAPER_DETAIL       = "detail"
	EVENT_SCRAPER_AUTOSCRAP    = "autoscrap"
	EVENT_SCRAPER_AUTOSCRAPING = "autoscraping"

	EVENT_INFO_FILE_DOWNLOAD    = "download"
	EVENT_INFO_FILE_DOWNLOADING = "downloading"
	EVENT_INFO_FILE_LOAD        = "load"
	EVENT_INFO_FILE_LOADING     = "loading"

	EVENT_COMIC_SEARCH   = "search"
	EVENT_COMIC_DETAIL   = "detail"
	EVENT_COMIC_LOAD     = "load"
	EVENT_COMIC_LOADING  = "loading"
	EVENT_COMIC_SCRAP    = "scrap"
	EVENT_COMIC_SCRAPING = "scraping"

	EVENT_BOOK_LOAD    = "load"
	EVENT_BOOK_LOADING = "loading"
)

const (
	LANG_ZH_CN  = "zh-cn"
	LANG_ZH_TW  = "zh-tw"
	LANG_JA     = "ja"
	LANG_EN     = "en"
	LANG_KO     = "ko"
	LANG_UNKNOW = "unknow"
)

const (
	AGE_ADULT   = "adult"
	AGE_R15     = "r15"
	AGE_GENERAL = "general"
)
