package domain

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jaymart1983/homelab-ops/platform/pkg/mcp"
)

const closetMCPInstructions = `Closet is a personal AI wardrobe, outfit stylist, and smart packing list manager.
Use these tools to browse and search the user's wardrobe items, check stylist preferences and live local weather, ask the AI stylist for outfit recommendations grounded in real item IDs, save curated outfits, and view or create destination packing plans.`

// RegisterMCP configures Closet's MCP server metadata, icons, and domain tools.
func (s *Service) RegisterMCP(srv *mcp.Server) {
	origin := strings.TrimRight(s.Cfg.PublicOrigin, "/")
	var icons []mcp.Icon
	if origin != "" {
		icons = []mcp.Icon{
			{Src: origin + "/mcp-icon.png", MIMEType: "image/png", Sizes: []string{"512x512"}},
			{Src: origin + "/icon-192.png", MIMEType: "image/png", Sizes: []string{"192x192"}},
			{Src: origin + "/logo.svg", MIMEType: "image/svg+xml", Sizes: []string{"any"}},
		}
	}
	srv.SetServerInfo(mcp.ServerInfo{
		Name:         "closet",
		Title:        "Closet",
		Version:      "1.0.0",
		Description:  "Personal AI wardrobe organizer, outfit stylist, and smart packing list builder.",
		WebsiteURL:   origin,
		Icons:        icons,
		Instructions: closetMCPInstructions,
	})

	requireUser := func(p *mcp.Principal) (string, error) {
		if p == nil || p.UserID == "" {
			return "", errors.New("authenticated user principal required")
		}
		return p.UserID, nil
	}

	// 1. list_wardrobe
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "list_wardrobe",
		Description:   "List wardrobe items with optional category, search query, and favorites filters.",
		RequiredScope: mcp.ScopeRead,
		InputSchema: objSchema(map[string]any{
			"category":        map[string]any{"type": "string", "description": "Optional category (top, bottom, dress, outerwear, shoes, bag, accessory, activewear, other)"},
			"query":           map[string]any{"type": "string", "description": "Optional keyword search across title, color, tags, pattern, notes"},
			"favorite_only":   map[string]any{"type": "boolean"},
			"exclude_laundry": map[string]any{"type": "boolean"},
		}),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var args struct {
				Category       string `json:"category"`
				Query          string `json:"query"`
				FavoriteOnly   bool   `json:"favorite_only"`
				ExcludeLaundry bool   `json:"exclude_laundry"`
			}
			_ = json.Unmarshal(raw, &args)
			items, err := s.ListItems(ctx, uid, ItemFilter{
				Category:       args.Category,
				Search:         args.Query,
				FavoriteOnly:   args.FavoriteOnly,
				ExcludeLaundry: args.ExcludeLaundry,
			})
			if err != nil {
				return nil, err
			}
			return map[string]any{"count": len(items), "items": items}, nil
		},
	})

	// 2. get_wardrobe_item
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "get_wardrobe_item",
		Description:   "Fetch complete details for a specific wardrobe item by UUID.",
		RequiredScope: mcp.ScopeRead,
		InputSchema: objSchema(map[string]any{
			"item_id": map[string]any{"type": "string", "description": "Wardrobe item UUID"},
		}, "item_id"),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var args struct {
				ItemID string `json:"item_id"`
			}
			_ = json.Unmarshal(raw, &args)
			return s.GetItem(ctx, uid, args.ItemID)
		},
	})

	// 3. update_wardrobe_item
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "update_wardrobe_item",
		Description:   "Update metadata, favorite status, laundry status, or log a wear for a wardrobe item.",
		RequiredScope: mcp.ScopeWrite,
		InputSchema: objSchema(map[string]any{
			"item_id":      map[string]any{"type": "string"},
			"title":        map[string]any{"type": "string"},
			"category":     map[string]any{"type": "string"},
			"notes":        map[string]any{"type": "string"},
			"favorite":     map[string]any{"type": "boolean"},
			"in_laundry":   map[string]any{"type": "boolean"},
			"log_worn_now": map[string]any{"type": "boolean"},
		}, "item_id"),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var args struct {
				ItemID string `json:"item_id"`
				ItemPatch
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			return s.UpdateItem(ctx, uid, args.ItemID, args.ItemPatch)
		},
	})

	// 4. get_stylist_preferences
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "get_stylist_preferences",
		Description:   "Get the user's stylist preferences, home location, standing considerations, and custom style rules.",
		RequiredScope: mcp.ScopeRead,
		InputSchema:   objSchema(map[string]any{}),
		Handler: func(ctx context.Context, p *mcp.Principal, _ json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			prefs, err := s.GetPreferences(ctx, uid)
			if err != nil {
				return nil, err
			}
			weather, _ := s.FetchUserLiveWeather(ctx, uid, "")
			return map[string]any{"preferences": prefs, "live_weather": weather}, nil
		},
	})

	// 5. ask_stylist
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "ask_stylist",
		Description:   "Ask the Closet AI Stylist for outfit ideas using the user's real wardrobe, live local weather, and standing considerations.",
		RequiredScope: mcp.ScopeWrite,
		InputSchema: objSchema(map[string]any{
			"prompt":    map[string]any{"type": "string", "description": "Styling question or occasion (e.g. 'Casual brunch today, lots of walking')"},
			"location":  map[string]any{"type": "string", "description": "Optional city/ZIP override for live weather"},
			"thread_id": map[string]any{"type": "string", "description": "Optional existing thread UUID to continue"},
		}, "prompt"),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var args struct {
				Prompt   string `json:"prompt"`
				Location string `json:"location"`
				ThreadID string `json:"thread_id"`
			}
			_ = json.Unmarshal(raw, &args)
			thread, _, asst, err := s.SendStylistMessage(ctx, uid, args.ThreadID, args.Prompt, "", args.Location)
			if err != nil {
				return nil, err
			}
			return map[string]any{"thread": thread, "response": asst}, nil
		},
	})

	// 6. list_outfits
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "list_outfits",
		Description:   "List saved outfits in the user's Closet.",
		RequiredScope: mcp.ScopeRead,
		InputSchema:   objSchema(map[string]any{}),
		Handler: func(ctx context.Context, p *mcp.Principal, _ json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			outfits, err := s.ListOutfits(ctx, uid)
			if err != nil {
				return nil, err
			}
			return map[string]any{"outfits": outfits}, nil
		},
	})

	// 7. save_outfit
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "save_outfit",
		Description:   "Save a curated outfit referencing real wardrobe item UUIDs.",
		RequiredScope: mcp.ScopeWrite,
		InputSchema: objSchema(map[string]any{
			"name":     map[string]any{"type": "string"},
			"occasion": map[string]any{"type": "string"},
			"notes":    map[string]any{"type": "string"},
			"item_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}, "name", "item_ids"),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var args struct {
				Name     string   `json:"name"`
				Occasion string   `json:"occasion"`
				Notes    string   `json:"notes"`
				ItemIDs  []string `json:"item_ids"`
			}
			_ = json.Unmarshal(raw, &args)
			return s.CreateOutfit(ctx, uid, args.Name, args.Occasion, args.Notes, args.ItemIDs, nil)
		},
	})

	// 8. list_packing_trips
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "list_packing_trips",
		Description:   "List smart packing trips and progress for the user.",
		RequiredScope: mcp.ScopeRead,
		InputSchema:   objSchema(map[string]any{}),
		Handler: func(ctx context.Context, p *mcp.Principal, _ json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			trips, err := s.ListPackingTrips(ctx, uid)
			if err != nil {
				return nil, err
			}
			return map[string]any{"trips": trips}, nil
		},
	})

	// 9. create_packing_trip
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "create_packing_trip",
		Description:   "Build an AI capsule packing list and day-by-day outfit itinerary for a trip using destination weather and the user's real wardrobe.",
		RequiredScope: mcp.ScopeWrite,
		InputSchema: objSchema(map[string]any{
			"destination":    map[string]any{"type": "string"},
			"days_count":     map[string]any{"type": "integer"},
			"start_date":     map[string]any{"type": "string", "description": "Optional YYYY-MM-DD"},
			"end_date":       map[string]any{"type": "string", "description": "Optional YYYY-MM-DD"},
			"occasion_notes": map[string]any{"type": "string"},
		}, "destination"),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var req CreatePackingTripRequest
			_ = json.Unmarshal(raw, &req)
			return s.CreatePackingTrip(ctx, uid, req)
		},
	})
}

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}
