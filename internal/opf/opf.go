// Package opf 生成 Calibre 风格的 OPF 2.0 元数据文件。
package opf

import (
	"encoding/xml"
	"os"
)

const (
	NSOPF = "http://www.idpf.org/2007/opf"
	NSDC  = "http://purl.org/dc/elements/1.1/"
)

// Package 是 OPF 根节点
type Package struct {
	XMLName xml.Name `xml:"package"`

	Version          string `xml:"version,attr"`
	UniqueIdentifier string `xml:"unique-identifier,attr"`

	Metadata Metadata `xml:"metadata"`
	Guide    Guide    `xml:"guide"`
}

// Metadata 元数据
type Metadata struct {
	Identifiers  []Identifier `xml:"http://purl.org/dc/elements/1.1/ identifier"`
	Titles       []string     `xml:"http://purl.org/dc/elements/1.1/ title"`
	Creators     []Person     `xml:"http://purl.org/dc/elements/1.1/ creator"`
	Contributors []Person     `xml:"http://purl.org/dc/elements/1.1/ contributor"`

	Dates        []string      `xml:"http://purl.org/dc/elements/1.1/ date"`
	Descriptions []Description `xml:"http://purl.org/dc/elements/1.1/ description"`
	Publishers   []string      `xml:"http://purl.org/dc/elements/1.1/ publisher"`
	Languages    []string      `xml:"http://purl.org/dc/elements/1.1/ language"`
	Subjects     []string      `xml:"http://purl.org/dc/elements/1.1/ subject"`
	Category     []string      `xml:"http://purl.org/dc/elements/1.1/ category"`

	Metas []Meta `xml:"meta"`
}

// Identifier 标识符
type Identifier struct {
	ID     string `xml:"id,attr"`
	Scheme string `xml:"http://www.idpf.org/2007/opf scheme,attr"`
	Value  string `xml:",chardata"`
}

// Person 作者、译者、贡献者等
type Person struct {
	FileAs string `xml:"http://www.idpf.org/2007/opf file-as,attr"`
	Role   string `xml:"http://www.idpf.org/2007/opf role,attr"`
	Value  string `xml:",chardata"`
}

type Description struct {
	Value string `xml:",cdata"`
}

// Meta 自定义元数据
type Meta struct {
	Name     string `xml:"name,attr"`
	Content  string `xml:"content,attr"`
	Property string `xml:"property,attr"`
	Value    string `xml:",chardata"`
}

// Guide 导航信息
type Guide struct {
	References []Reference `xml:"reference"`
}

type Reference struct {
	Type  string `xml:"type,attr"`
	Title string `xml:"title,attr"`
	Href  string `xml:"href,attr"`
}

func ReadOPF(path string) (*Package, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var p Package

	if err := xml.Unmarshal(data, &p); err != nil {
		return nil, err
	}

	return &p, nil
}

func WriteOPF(path string, p *Package) error {
	data, err := xml.MarshalIndent(p, "", "    ")
	if err != nil {
		return err
	}

	data = append([]byte(xml.Header), data...)

	return os.WriteFile(path, data, 0o644)
}
