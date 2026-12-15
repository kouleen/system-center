package message

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/kouleen/common/message"
	"github.com/kouleen/common/pkg/logutil"
	"github.com/kouleen/idl/kitex_gen/common"
	"github.com/kouleen/idl/kitex_gen/system"
	"github.com/kouleen/system-center/service"
)

const (
	defaultChangeLogBatchSize = 500
	changeLogBatchSizeEnv     = "SYSTEM_CHANGE_LOG_BATCH_SIZE"
)

// changeLogBatchSize 单次落库的变更条数，避免大 DDL 一次写入过多行、超过处理超时。
var changeLogBatchSize = loadChangeLogBatchSize()

func loadChangeLogBatchSize() int {
	raw := os.Getenv(changeLogBatchSizeEnv)
	if raw == "" {
		return defaultChangeLogBatchSize
	}
	size, err := strconv.Atoi(raw)
	if err != nil || size <= 0 {
		return defaultChangeLogBatchSize
	}
	return size
}

type DDLLog struct{}

func (DDLLog) Queue() string {
	return common.SYSTEM_CHANGE_LOG_QUEUE
}

// RetryPolicy 落库失败多为 DB 抖动，按 5s/30s/2m 退避重试，超限进死信队列。
func (DDLLog) RetryPolicy() message.RetryPolicy {
	return message.RetryPolicy{
		Backoffs: []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute},
	}
}

func (DDLLog) HandleMessage(ctx context.Context, msg *message.Message) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logutil.CtxError(ctx, "recover panic err: %#v", r)
			err = message.Permanent(fmt.Errorf("panic: %v", r))
		}
	}()
	var req []*system.SystemChangeLogRequest
	if uerr := json.Unmarshal(msg.Body, &req); uerr != nil {
		return message.Permanent(uerr)
	}
	if len(req) == 0 {
		return message.Permanent(errors.New("empty change log batch"))
	}

	if req[0].GetSchema() == "live_system" && req[0].GetTable() == "system_change_log" {
		return nil
	}

	// 按批拆分落库：一条大 DDL 可能产生数万条变更，整批写入容易超过处理超时。
	// 分片种子带上起始下标，配合主键冲突忽略，重投时已落库的分片不会重复插入。
	for start := 0; start < len(req); start += changeLogBatchSize {
		end := start + changeLogBatchSize
		if end > len(req) {
			end = len(req)
		}
		seed := ""
		if msg.MessageID != "" {
			seed = fmt.Sprintf("%s:%d", msg.MessageID, start)
		}
		if berr := service.BatchCreateChangeLog(ctx, req[start:end], seed); berr != nil {
			return berr
		}
	}
	return nil
}

func init() {
	message.MustRegisterConsumer(new(DDLLog))
}
