package domain

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jaymart1983/homelab-ops/platform/pkg/mcp"
)

const closetMCPInstructions = `Closet is a personal AI wardrobe, Personal Space organizer, AI Sync Routines engine, Virtual Try-On Fitting Room, Style Explore Shopper, outfit stylist, and smart packing list manager.
Use these tools to browse wardrobe items, inspect Personal Space tiles, trigger AI Sync Routines, browse Virtual Try-On looks and Style Explore recommendations, ask the AI stylist for outfit recommendations grounded in real item IDs, save curated outfits, and build destination packing plans.`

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
		Version:      "2.0.0",
		Description:  "Personal AI wardrobe, Personal Space tiles, AI sync routines, Virtual Try-On fitting room, Style Explore shopper, outfit stylist, and smart packing list builder.",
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
		Description:   "List wardrobe items with optional category, garment_slot, search query, and favorites filters.",
		RequiredScope: mcp.ScopeRead,
		InputSchema: objSchema(map[string]any{
			"category":        map[string]any{"type": "string", "description": "Optional category (top, bottom, dress, outerwear, shoes, bag, accessory, activewear, other)"},
			"garment_slot":    map[string]any{"type": "string", "description": "Optional garment slot (upper, lower, dress, outerwear, socks, shoes, underwear, bra, accessory)"},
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
				GarmentSlot    string `json:"garment_slot"`
				Query          string `json:"query"`
				FavoriteOnly   bool   `json:"favorite_only"`
				ExcludeLaundry bool   `json:"exclude_laundry"`
			}
			_ = json.Unmarshal(raw, &args)
			items, err := s.ListItems(ctx, uid, ItemFilter{
				Category:       args.Category,
				GarmentSlot:    args.GarmentSlot,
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
		Description:   "Update metadata, garment_slot, favorite status, laundry status, or log a wear for a wardrobe item.",
		RequiredScope: mcp.ScopeWrite,
		InputSchema: objSchema(map[string]any{
			"item_id":      map[string]any{"type": "string"},
			"title":        map[string]any{"type": "string"},
			"category":     map[string]any{"type": "string"},
			"garment_slot": map[string]any{"type": "string"},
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
		Description:   "Ask the Closet AI Stylist for outfit ideas using the user's real wardrobe, Personal Space My Style notes, live local weather, and standing considerations.",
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
		Description:   "Build an AI capsule packing list and day-by-day outfit itinerary for a trip using destination weather, Personal Space Travel Essentials, and the user's real wardrobe.",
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

	// 10. list_space_tiles
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "list_space_tiles",
		Description:   "List the user's Personal Space tiles (Closet Clothes, My Style, Travel Essentials, and custom tiles with modular blocks).",
		RequiredScope: mcp.ScopeRead,
		InputSchema:   objSchema(map[string]any{}),
		Handler: func(ctx context.Context, p *mcp.Principal, _ json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			tiles, err := s.ListSpaceTiles(ctx, uid)
			if err != nil {
				return nil, err
			}
			return map[string]any{"count": len(tiles), "tiles": tiles}, nil
		},
	})

	// 11. list_routines
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "list_routines",
		Description:   "List tile-linked AI routines (closet_sync, style_profile, custom) and their latest run summaries.",
		RequiredScope: mcp.ScopeRead,
		InputSchema:   objSchema(map[string]any{}),
		Handler: func(ctx context.Context, p *mcp.Principal, _ json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			routines, err := s.ListRoutines(ctx, uid)
			if err != nil {
				return nil, err
			}
			return map[string]any{"count": len(routines), "routines": routines}, nil
		},
	})

	// 12. run_routine
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "run_routine",
		Description:   "Trigger a tile-linked AI routine by UUID (for example, syncing new/removed photos from linked Personal Space tiles).",
		RequiredScope: mcp.ScopeWrite,
		InputSchema: objSchema(map[string]any{
			"routine_id": map[string]any{"type": "string", "description": "AI routine UUID"},
		}, "routine_id"),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var args struct {
				RoutineID string `json:"routine_id"`
			}
			_ = json.Unmarshal(raw, &args)
			rt, runRec, err := s.RunRoutine(ctx, uid, args.RoutineID)
			if err != nil {
				return nil, err
			}
			return map[string]any{"routine": rt, "run": runRec}, nil
		},
	})

	// 13. list_explore_recommendations
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "list_explore_recommendations",
		Description:   "List AI Style Explore shopping recommendations and wishlist items.",
		RequiredScope: mcp.ScopeRead,
		InputSchema: objSchema(map[string]any{
			"wishlist_only": map[string]any{"type": "boolean"},
		}),
		Handler: func(ctx context.Context, p *mcp.Principal, raw json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			var args struct {
				WishlistOnly bool `json:"wishlist_only"`
			}
			_ = json.Unmarshal(raw, &args)
			recs, err := s.ListExploreRecommendations(ctx, uid, args.WishlistOnly, 40)
			if err != nil {
				return nil, err
			}
			return map[string]any{"count": len(recs), "recommendations": recs}, nil
		},
	})

	// 14. list_tryon_sessions
	srv.RegisterTool(mcp.ToolDefinition{
		Name:          "list_tryon_sessions",
		Description:   "List Virtual Try-On Fitting Room sessions and favorite looks.",
		RequiredScope: mcp.ScopeRead,
		InputSchema:   objSchema(map[string]any{}),
		Handler: func(ctx context.Context, p *mcp.Principal, _ json.RawMessage) (any, error) {
			uid, err := requireUser(p)
			if err != nil {
				return nil, err
			}
			sessions, err := s.ListTryOnSessions(ctx, uid)
			if err != nil {
				return nil, err
			}
			return map[string]any{"count": len(sessions), "sessions": sessions}, nil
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
