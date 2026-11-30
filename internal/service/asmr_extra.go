package service

import (
	"context"
	"fmt"

	"izumi/internal/handler"
	"izumi/model"

	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/tools"
)

var AsmrBasicSearchNode = []AsmrWhereNodeFunc{
	AsmrWhereNodeKeyword,
	AsmrWhereNodeTag,
	AsmrWhereNodeStaff,
}

func AsmrWhereNodeKeyword(ctx context.Context, param handler.AsmrListReq, node *meta.WhereNode, opt *meta.ListOption) (n *meta.WhereNode, o *meta.ListOption) {
	keyword := tools.TrimBlankChar(param.Keyword)
	if keyword != "" {
		node.Next = &meta.WhereNode{
			Conditions: []*meta.Condition{
				{
					Field:    "asmr_work.title",
					Operator: meta.LIKE,
					Value:    fmt.Sprintf("%%%s%%", keyword),
				},
				{
					Field:    "array_to_string(asmr_work.rel_ids, ',')",
					Operator: "ILIKE",
					Value:    fmt.Sprintf("%%%s%%", keyword),
				},
			},
		}
		if param.FullText {
			node.Next.Conditions = append(node.Next.Conditions, []*meta.Condition{
				{
					Field:    "description",
					Operator: meta.LIKE,
					Value:    fmt.Sprintf("%%%s%%", keyword),
				},
			}...)
		}

		opt.Join = append(opt.Join, &meta.Join{
			Method:         meta.INNER_JOIN,
			Table:          model.ASMR{}.TableName(),
			JoinTable:      model.ASMRWork{}.TableName(),
			TableField:     "id",
			JoinTableField: "asmr_id",
		})

		node = node.Next
	}
	return node, opt
}

func AsmrWhereNodeTag(ctx context.Context, param handler.AsmrListReq, node *meta.WhereNode, opt *meta.ListOption) (n *meta.WhereNode, o *meta.ListOption) {
	if len(param.TagIDs) < 1 {
		return node, opt
	}

	defer func() {
		o = opt
		n = node
	}()
	opt.GetOption.Join = append(opt.GetOption.Join, &meta.Join{
		Method:         meta.INNER_JOIN,
		Table:          model.ASMR{}.TableName(),
		JoinTable:      model.ASMRTag{}.TableName(),
		TableField:     "id",
		JoinTableField: "asmr_id",
		JoinTableCondition: []meta.Condition{{
			Field:    "tag_id",
			Operator: meta.IN,
			Value:    param.TagIDs,
		}},
	})
	opt.Group = meta.Group{
		Fields: []string{"asmr.id"},
		Having: &meta.WhereNode{
			Conditions: []*meta.Condition{
				{
					Field:    "COUNT(DISTINCT tag_id)",
					Operator: meta.EQUAL,
					Value:    len(param.TagIDs),
				},
			},
		},
	}
	return
}

func AsmrWhereNodeStaff(ctx context.Context, param handler.AsmrListReq, node *meta.WhereNode, opt *meta.ListOption) (*meta.WhereNode, *meta.ListOption) {
	if param.Staff == "" {
		return node, opt
	}
	opt.GetOption.Join = append(opt.GetOption.Join, &meta.Join{
		Method:         meta.INNER_JOIN,
		Table:          model.ASMR{}.TableName(),
		JoinTable:      model.ASMRStaff{}.TableName(),
		TableField:     "id",
		JoinTableField: "asmr_id",
	}, &meta.Join{
		Method:         meta.INNER_JOIN,
		Table:          model.ASMRStaff{}.TableName(),
		JoinTable:      model.Person{}.TableName(),
		TableField:     "person_id",
		JoinTableField: "id",
		JoinTableCondition: []meta.Condition{
			{
				Field:    "name",
				Operator: meta.EQUAL,
				Value:    param.Staff,
			},
		},
	})
	return node, opt
}
