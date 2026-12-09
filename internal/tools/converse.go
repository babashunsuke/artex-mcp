package tools

import (
	"context"
	"net/http"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getConversationIn struct {
	ID    string `json:"id" jsonschema:"conversation id (from list_conversations)"`
	Since string `json:"since,omitempty" jsonschema:"cursor: return messages after this one (use the cursor from a previous call)"`
	Limit int    `json:"limit,omitempty" jsonschema:"messages to return (default 200, max 1000)"`
}

type startConversationIn struct {
	AgentKey     string `json:"agent_key" jsonschema:"agent to talk to, e.g. mainagent or pentest (from list_agents)"`
	Title        string `json:"title,omitempty" jsonschema:"optional conversation title"`
	LLMProfileID int64  `json:"llm_profile_id,omitempty" jsonschema:"optional LLM profile id to pin (from list_llm_profiles); 0 uses the default"`
}

type sendMessageIn struct {
	ID      string `json:"id" jsonschema:"conversation id to post into"`
	Message string `json:"message" jsonschema:"the message to send to the agent; this starts the agent running"`
}

type conversationIDIn struct {
	ID string `json:"id" jsonschema:"conversation id"`
}

// registerConverse adds the Phase 3b conversation tools (converse mode): read
// the main-agent chat and drive it. Reads are readOnly; the three POST tools
// change state and may make the agent act, so they are write tools.
func registerConverse(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_conversations",
		Description: "List agent conversations (the interactive main-agent/pentest chats) with their ids and titles.",
		Annotations: readOnly("List conversations"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/conversations", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		id := firstID(m, "conversations")
		hint(m, "Read one conversation's messages with get_conversation(id).",
			nextStep{"get_conversation", map[string]any{"id": id}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_conversation",
		Description: "Get a conversation's messages (newest page), whether the agent is currently running, and a cursor to page with since.",
		Annotations: readOnly("Get conversation"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getConversationIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		q := client.Query{}.Str("since", in.Since).Int("limit", clamp(in.Limit, 200, 1000))
		v, err := d.API.GetJSON(ctx, "/api/conversations/"+id+"/messages", q)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 2000))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "start_conversation",
		Description: "Start a new conversation with an agent. Returns its id; post into it with send_conversation_message.",
		Annotations: writeTool("Start conversation"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in startConversationIn) (*mcp.CallToolResult, any, error) {
		key, err := seg("agent_key", in.AgentKey)
		if err != nil {
			return nil, nil, err
		}
		body := map[string]any{"agent_key": key}
		if in.Title != "" {
			body["title"] = in.Title
		}
		if in.LLMProfileID != 0 {
			body["llm_profile_id"] = in.LLMProfileID
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/conversations", body)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		if cid := idString(m["id"]); cid != "" {
			hint(m, "Send the first message with send_conversation_message(id, message).",
				nextStep{"send_conversation_message", map[string]any{"id": cid}})
		}
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "send_conversation_message",
		Description: "Post a message into a conversation. This starts the agent running; poll get_conversation(id) " +
			"for its reply (running turns false when it finishes).",
		Annotations: writeTool("Send conversation message"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sendMessageIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		msg, err := seg("message", in.Message)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/conversations/"+id+"/messages", map[string]any{"message": msg})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "The agent is now running. Read its reply with get_conversation(id).",
			nextStep{"get_conversation", map[string]any{"id": id}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "stop_conversation",
		Description: "Stop the agent's current run in a conversation.",
		Annotations: writeTool("Stop conversation"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in conversationIDIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/conversations/"+id+"/stop", nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})
}
