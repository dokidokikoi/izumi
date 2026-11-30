package asmrone

import (
	"fmt"
	"testing"

	"izumi/scraper/bangumi"
)

var asmroneScraper *AsmrOne

func init() {
	// zaplog.SetLogger(config.GetConfig().LogConfig)
	asmroneScraper = NewAsmrOne(map[string]string{
		"User-Agent": bangumi.DefaultHeader_UserAgent,
	}, "")
}

func TestGetASMRItem(t *testing.T) {
	asmr, err := asmroneScraper.GetASMRItem("RJ01683351")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(asmr)
}
