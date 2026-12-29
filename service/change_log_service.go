package service

import (
	"context"
	"errors"
	"hash/fnv"
	"os"
	"strconv"

	"github.com/bwmarrin/snowflake"
	"github.com/kouleen/idl/kitex_gen/system"
	"github.com/kouleen/system-center/modle"
	"github.com/kouleen/system-center/repository"
)

func QueryChangeLogPage(ctx context.Context, req *system.SystemChangeLogRequest) (r *system.SystemChangeLogPageResponse, err error) {
	list, total, err := repository.QueryChangeLogPage(ctx, req)
	if err != nil {
		return
	}
	itemList := make([]*system.SystemChangeLogResponse, len(list))
	for index, item := range list {
		itemList[index] = item.ConvertResp()
	}
	return &system.SystemChangeLogPageResponse{
		Total:   total,
		Records: itemList,
	}, err
}

// BatchCreateChangeLog 批量落库变更日志。
// idSeed 非空时按 (idSeed, 行下标) 生成确定性的主键，配合唯一键冲突忽略，
// 保证分片落库失败重投时不会产生重复记录；为空时退回雪花 ID。
func BatchCreateChangeLog(ctx context.Context, reqList []*system.SystemChangeLogRequest, idSeed string) (err error) {
	var node *snowflake.Node
	if idSeed == "" {
		if node, err = snowflake.NewNode(1); err != nil {
			return
		}
	}
	entityList := make([]*modle.SystemChangeLog, len(reqList))
	for index, req := range reqList {
		id := changeLogID(idSeed, index)
		if node != nil {
			id = node.Generate().Int64()
		}
		entityList[index] = &modle.SystemChangeLog{
			ID:     id,
			Schema: req.GetSchema(),
			Table:  req.GetTable(),
			Action: req.GetAction(),
			Before: req.GetBefore(),
			After:  req.GetAfter(),
			Remark: req.Remark,
		}
	}
	return repository.BatchCreateChangeLog(ctx, entityList)
}

// changeLogID 由 seed 与行下标派生稳定的 int64 主键。
func changeLogID(seed string, index int) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(seed))
	_, _ = h.Write([]byte("#"))
	_, _ = h.Write([]byte(strconv.Itoa(index)))
	id := int64(h.Sum64() & 0x7FFFFFFFFFFFFFFF)
	if id == 0 {
		return 1
	}
	return id
}

func DeleteChangeLog(ctx context.Context, req *system.SystemChangeLogRequest) (r bool, err error) {
	dev := os.Getenv("DEV")
	if dev != "dev" {
		return false, errors.New("操作被拒绝")
	}
	if err = repository.BatchDeleteChangeLog(ctx, req.GetIdList()); err != nil {
		return
	}
	return true, nil
}
