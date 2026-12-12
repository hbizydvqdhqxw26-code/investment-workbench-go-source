package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contracts"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// PacketSchemaURL 是编译时的取址：schema 文件里的 $id 相对它解析，
// 用固定 URL 而不是本机路径，避免错误信息里出现机器相关的绝对路径。
const PacketSchemaURL = "https://guanlan.local/contracts/packet.schema.json"

// ContractsDirEnv 可把契约目录指到别处；Go 测试按仓内相对路径找，不必设。
const ContractsDirEnv = "GO_STOCK_CONTRACTS_DIR"

var (
	packetSchemaOnce sync.Once
	packetSchema     *jsonschema.Schema
	packetSchemaErr  error
)

// AppendPacketNote preserves the original JSON values, including large numbers.
func AppendPacketNote(raw []byte, extra string) ([]byte, error) {
	var packet map[string]json.RawMessage
	if err := json.Unmarshal(raw, &packet); err != nil {
		return nil, err
	}
	var note string
	_ = json.Unmarshal(packet["note"], &note)
	if note != "" {
		note += "\n"
	}
	packet["note"], _ = json.Marshal(note + extra)
	return json.Marshal(packet)
}

// ValidatePacket 按 contracts/packet.schema.json 校验一个数据包（C06）。
// 两端测试都用它：前端 toPacket() 与 Go wbPacket 的序列化结果必须通过同一份 schema。
func ValidatePacket(raw []byte) error {
	sch, err := packetSchemaInstance()
	if err != nil {
		return err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("数据包不是合法 JSON：%w", err)
	}
	if err := sch.Validate(doc); err != nil {
		return fmt.Errorf("数据包不符合 C06 外壳：%w", err)
	}
	return nil
}

// PacketSchemaPath 返回本次编译所用的 schema 文件路径。
func PacketSchemaPath() (string, error) {
	if dir := os.Getenv(ContractsDirEnv); dir != "" {
		p := filepath.Join(dir, "packet.schema.json")
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s 指向的目录里没有 packet.schema.json：%w", ContractsDirEnv, err)
		}
		return p, nil
	}
	if wd, err := os.Getwd(); err == nil {
		for dir := wd; ; {
			p := filepath.Join(dir, "contracts", "packet.schema.json")
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		p := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "contracts", "packet.schema.json"))
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("找不到 contracts/packet.schema.json：当前目录向上、包目录相对路径都没有")
}

func packetSchemaInstance() (*jsonschema.Schema, error) {
	packetSchemaOnce.Do(func() {
		var schema = contracts.PacketSchema
		if os.Getenv(ContractsDirEnv) != "" {
			path, err := PacketSchemaPath()
			if err != nil {
				packetSchemaErr = err
				return
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				packetSchemaErr = fmt.Errorf("读取 %s：%w", path, err)
				return
			}
			schema = string(raw)
		}
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(schema))
		if err != nil {
			packetSchemaErr = fmt.Errorf("解析 C06 schema：%w", err)
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource(PacketSchemaURL, doc); err != nil {
			packetSchemaErr = fmt.Errorf("登记 C06 schema：%w", err)
			return
		}
		sch, err := c.Compile(PacketSchemaURL)
		if err != nil {
			packetSchemaErr = fmt.Errorf("编译 C06 schema：%w", err)
			return
		}
		packetSchema = sch
	})
	if packetSchemaErr != nil {
		return nil, packetSchemaErr
	}
	return packetSchema, nil
}
