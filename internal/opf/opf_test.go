package opf

import (
	"fmt"
	"testing"
)

func TestReadOPF(t *testing.T) {
	// 读取 OPF
	book, err := ReadOPF("/home/doki/metadata.opf")
	if err != nil {
		panic(err)
	}

	// 打印元数据
	fmt.Println("Title:", book.Metadata.Titles)

	for _, author := range book.Metadata.Creators {
		fmt.Println("Author:", author.Value)
		fmt.Println("FileAs:", author.FileAs)
		fmt.Println("Role:", author.Role)
	}

	for _, id := range book.Metadata.Identifiers {
		fmt.Printf("Identifier: %s = %s\n", id.Scheme, id.Value)
	}

	for _, subject := range book.Metadata.Subjects {
		fmt.Println("Subject:", subject)
	}

	for _, meta := range book.Metadata.Metas {
		fmt.Printf("Meta: %s = %s\n", meta.Name, meta.Content)
	}

	// 修改元数据
	book.Metadata.Titles[0] = "New Title"

	book.Metadata.Subjects = append(
		book.Metadata.Subjects,
		"New Tag",
	)

	// 写入新的 OPF
	if err := WriteOPF("output.opf", book); err != nil {
		panic(err)
	}

	fmt.Println("OPF saved successfully")
}
