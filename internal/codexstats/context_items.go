package codexstats

import (
	"encoding/json"
	"hash/maphash"
	"regexp"
	"strings"
)

// 白名单结构只存在于单行解析期间，省略图片、加密推理及原始身份信息。
type contextItem struct {
	Type      string            `json:"type"`
	Role      string            `json:"role"`
	CallID    string            `json:"call_id"`
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Arguments string            `json:"arguments"`
	Input     string            `json:"input"`
	Content   []contextText     `json:"content"`
	Output    json.RawMessage   `json:"output"`
	Tools     []json.RawMessage `json:"tools"`
	Metadata  struct {
		Items []struct {
			Provenance struct {
				Type      string `json:"type"`
				Namespace string `json:"namespace"`
			} `json:"provenance"`
		} `json:"content_item_metadata"`
	} `json:"internal_chat_message_metadata_passthrough"`
}

type contextText struct {
	Text string `json:"text"`
}

// 嵌套调用仅以模型可见的 exec 调用和配对结果计一次。McpToolCall 事件
// 可能列出同一批次内的多个内部操作，不能再把这些副本计入上下文。
var mcpInvocation = regexp.MustCompile(`\btools\.mcp__[A-Za-z0-9_]+\s*\(`)

func (c *contextTracker) include(item *contextItem) {
	b := &c.visible
	switch item.Type {
	case "message":
		for i, part := range item.Content {
			var source, namespace string
			if i < len(item.Metadata.Items) {
				prov := item.Metadata.Items[i].Provenance
				source, namespace = prov.Type, prov.Namespace
			}
			c.message(item.Role, source, namespace, part.Text)
		}
	case "additional_tools":
		for _, tool := range item.Tools {
			var t struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(tool, &t) != nil {
				continue
			}
			n := textUnits(string(tool))
			if strings.HasPrefix(t.Name, "mcp__") {
				b.MCP += n
			} else {
				b.Tools += n
			}
		}
	case "function_call", "custom_tool_call":
		mcp := strings.HasPrefix(item.Namespace, "mcp__") || strings.HasPrefix(item.Name, "mcp__") ||
			(item.Name == "exec" && (mcpInvocation.MatchString(item.Input) || mcpInvocation.MatchString(item.Arguments)))
		if item.CallID != "" {
			if c.calls == nil {
				c.calls = make(map[uint64]bool)
			}
			if len(c.calls) >= 256 {
				clear(c.calls)
				b.Partial = true
			}
			c.calls[maphash.String(contextSeed, item.CallID)] = mcp
		}
		n := textUnits(item.Name) + textUnits(item.Arguments) + textUnits(item.Input) + textUnits(item.Namespace)
		if mcp {
			b.MCP += n
		} else {
			b.Tools += n
		}
	case "custom_tool_call_output", "function_call_output":
		key := maphash.String(contextSeed, item.CallID)
		mcp, known := c.calls[key]
		delete(c.calls, key)
		if strings.HasPrefix(item.Name, "mcp__") || strings.HasPrefix(item.Namespace, "mcp__") {
			mcp, known = true, true
		}
		if !known {
			b.Partial = true
			return
		}
		var n int64
		if len(item.Output) > 0 && item.Output[0] == '"' {
			var s string
			if json.Unmarshal(item.Output, &s) == nil {
				n = textUnits(s)
			}
		} else {
			var parts []contextText
			if json.Unmarshal(item.Output, &parts) == nil {
				for _, part := range parts {
					n += textUnits(part.Text)
				}
			}
		}
		if mcp {
			b.MCP += n
		} else {
			b.Tools += n
		}
	}
}

func (c *contextTracker) message(role, source, namespace, text string) {
	s := strings.TrimSpace(text)
	if s == "" {
		return
	}
	b := &c.visible
	switch {
	case source == "user":
		b.Conversation += textUnits(s)
	case source == "skills" || strings.HasPrefix(s, "<skills_instructions>") || strings.HasPrefix(s, "<skill>"):
		if role == "developer" || strings.HasPrefix(s, "<skills_instructions>") {
			// 技能清单可重复注入，以最新目录为准，有 usage 时不重复计数。
			c.skillList = textUnits(s)
		} else {
			b.Skills += textUnits(s)
		}
	case strings.HasPrefix(s, "<tools>"):
		c.mcpList, c.toolList = 0, 0
		for line := range strings.SplitSeq(s, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "- mcp__") {
				c.mcpList += textUnits(line)
			} else {
				c.toolList += textUnits(line)
			}
		}
	case source == "tool" || strings.HasPrefix(s, "<subagent_notification>"):
		if strings.HasPrefix(namespace, "mcp__") {
			b.MCP += textUnits(s)
		} else {
			b.Tools += textUnits(s)
		}
	case source == "harness" || source == "agents_md" || source == "developer_instructions" ||
		role == "developer" || role == "system" || strings.HasPrefix(s, "<environment_context>") ||
		strings.HasPrefix(s, "# AGENTS.md instructions") || strings.HasPrefix(s, "<INSTRUCTIONS>"):
		b.Instructions += textUnits(s)
	case role == "assistant" || role == "user":
		b.Conversation += textUnits(s)
	}
}
