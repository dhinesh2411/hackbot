package store

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

type CoverageMatrixRow struct {
	Host               string `json:"host"`
	Method             string `json:"method"`
	Path               string `json:"path"`
	VulnerabilityClass string `json:"vulnerability_class"`
	PrincipalName      string `json:"principal_name"`
}

type CoverageMatrixSummary struct {
	Total       int                 `json:"total"`
	Tested      int                 `json:"tested"`
	Untested    int                 `json:"untested"`
	TopUntested []CoverageMatrixRow `json:"top_untested"`
}

type matrixPrincipal struct {
	ID   uuid.UUID
	Name string
}

func (s *Store) CoverageMatrixSummary(ctx context.Context, engagementID uuid.UUID, limit int) (CoverageMatrixSummary, error) {
	if limit <= 0 {
		limit = 25
	}
	var profile string
	if err := s.pool.QueryRow(ctx, `SELECT coverage_profile FROM engagements WHERE id=$1`, engagementID).Scan(&profile); err != nil {
		return CoverageMatrixSummary{}, mapErr(err)
	}
	classes := model.CoverageClasses(profile)
	if limit > 200 {
		limit = 200
	}
	endpoints, err := s.ListEndpoints(ctx, engagementID)
	if err != nil {
		return CoverageMatrixSummary{}, err
	}
	tests, err := s.ListEndpointTests(ctx, engagementID)
	if err != nil {
		return CoverageMatrixSummary{}, err
	}
	principals, err := s.ListPrincipals(ctx, engagementID)
	if err != nil {
		return CoverageMatrixSummary{}, err
	}
	plist := make([]matrixPrincipal, 0, len(principals)+1)
	for _, p := range principals {
		plist = append(plist, matrixPrincipal{ID: p.ID, Name: p.Name})
	}
	// Unauthenticated is always a matrix identity. Tests with a NULL
	// principal_id (including rows whose principal was deleted) land here.
	plist = append(plist, matrixPrincipal{ID: uuid.Nil, Name: "unauthenticated"})
	tested := map[string]bool{}
	for _, t := range tests {
		if t.Result == "untested" || t.Result == "" {
			continue
		}
		pid := uuid.Nil
		if t.PrincipalID != nil {
			pid = *t.PrincipalID
		}
		tested[fmt.Sprintf("%s|%s|%s", t.EndpointID, t.VulnerabilityClass, pid)] = true
	}
	summary := CoverageMatrixSummary{}
	rows := make([]CoverageMatrixRow, 0)
	for _, ep := range endpoints {
		for _, class := range classes {
			for _, p := range plist {
				summary.Total++
				key := fmt.Sprintf("%s|%s|%s", ep.ID, class, p.ID)
				if tested[key] {
					summary.Tested++
					continue
				}
				summary.Untested++
				name := p.Name
				if name == "" {
					name = "unauthenticated"
				}
				rows = append(rows, CoverageMatrixRow{
					Host: ep.Host, Method: ep.Method, Path: ep.Path,
					VulnerabilityClass: class, PrincipalName: name,
				})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Host != rows[j].Host {
			return rows[i].Host < rows[j].Host
		}
		if rows[i].Path != rows[j].Path {
			return rows[i].Path < rows[j].Path
		}
		if rows[i].Method != rows[j].Method {
			return rows[i].Method < rows[j].Method
		}
		if rows[i].VulnerabilityClass != rows[j].VulnerabilityClass {
			return rows[i].VulnerabilityClass < rows[j].VulnerabilityClass
		}
		return rows[i].PrincipalName < rows[j].PrincipalName
	})
	if len(rows) > limit {
		rows = rows[:limit]
	}
	summary.TopUntested = rows
	return summary, nil
}
