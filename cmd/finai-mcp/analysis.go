package main

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type suggestInput struct {
	Description string `json:"description" jsonschema:"Descripción del ingreso o gasto a clasificar"`
	Type        string `json:"type" jsonschema:"income para ingresos o expense para gastos"`
}

type suggestion struct {
	ID             string `json:"category_id"`
	Name           string `json:"name"`
	NameMatch      bool   `json:"name_match"`
	HistoryMatches int    `json:"history_matches"`
}

type suggestResult struct {
	Suggestions []suggestion `json:"suggestions"`
}

func descriptionKey(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(text))
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), " ")
}

func (a *apiClient) suggestCategories(ctx context.Context, input suggestInput) (suggestResult, error) {
	description := descriptionKey(input.Description)
	if description == "" || !categoryType(input.Type) {
		return suggestResult{}, errors.New("indica una descripción y un tipo income o expense")
	}
	categories, err := a.categories(ctx)
	if err != nil {
		return suggestResult{}, err
	}
	result := suggestResult{Suggestions: []suggestion{}}
	candidates := make(map[string]*suggestion)
	for _, category := range categories {
		if string(category.Type) != input.Type {
			continue
		}
		name := descriptionKey(category.Name)
		candidates[category.ID] = &suggestion{
			ID: category.ID, Name: category.Name,
			NameMatch: name != "" && strings.Contains(" "+description+" ", " "+name+" "),
		}
	}
	if len(candidates) == 0 {
		return result, nil
	}

	now := time.Now().UTC()
	transactions, err := a.transactions(ctx, dateRange{
		Start: now.AddDate(-1, 0, 0).Format(time.DateOnly),
		End:   now.Format(time.DateOnly),
	})
	if err != nil {
		return suggestResult{}, err
	}
	for _, tx := range transactions {
		if tx.Type == input.Type && tx.CategoryID != nil {
			if candidate := candidates[*tx.CategoryID]; candidate != nil && descriptionKey(tx.Description) == description {
				candidate.HistoryMatches++
			}
		}
	}
	for _, candidate := range candidates {
		if candidate.NameMatch || candidate.HistoryMatches > 0 {
			result.Suggestions = append(result.Suggestions, *candidate)
		}
	}
	slices.SortFunc(result.Suggestions, func(a, b suggestion) int {
		if order := cmp.Compare(b.HistoryMatches, a.HistoryMatches); order != 0 {
			return order
		}
		if a.NameMatch != b.NameMatch {
			if a.NameMatch {
				return -1
			}
			return 1
		}
		if order := cmp.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	if len(result.Suggestions) > 5 {
		result.Suggestions = result.Suggestions[:5]
	}
	return result, nil
}

type categoryTotal struct {
	CategoryID string  `json:"category_id,omitempty"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Amount     float64 `json:"amount"`
	Count      int     `json:"count"`
}

type currencyTotal struct {
	Currency   string          `json:"currency"`
	Income     float64         `json:"income"`
	Expenses   float64         `json:"expenses"`
	Net        float64         `json:"net"`
	Categories []categoryTotal `json:"categories"`
}

type reportResult struct {
	dateRange
	Currencies []currencyTotal `json:"currencies"`
}

func (a *apiClient) report(ctx context.Context, dates dateRange) (reportResult, error) {
	if err := dates.validate(); err != nil {
		return reportResult{}, err
	}
	txs, err := a.transactions(ctx, dates)
	if err != nil {
		return reportResult{}, err
	}
	accounts, err := a.accounts(ctx)
	if err != nil {
		return reportResult{}, err
	}
	categories, err := a.categories(ctx)
	if err != nil {
		return reportResult{}, err
	}
	currencyByAccount := make(map[string]string, len(accounts))
	for _, account := range accounts {
		currencyByAccount[account.ID] = account.Currency
	}
	nameByCategory := make(map[string]string, len(categories))
	for _, category := range categories {
		nameByCategory[category.ID] = category.Name
	}

	type categoryKey struct{ currency, kind, id string }
	totals := make(map[categoryKey]categoryTotal)
	for _, tx := range txs {
		if !categoryType(tx.Type) {
			continue
		}
		currency := currencyByAccount[tx.AccountID]
		if currency == "" {
			return reportResult{}, errors.New("no se pudo identificar la moneda de un movimiento del periodo")
		}
		var id string
		if tx.CategoryID != nil {
			id = *tx.CategoryID
		}
		key := categoryKey{currency: currency, kind: tx.Type, id: id}
		total := totals[key]
		total.Amount += tx.Amount
		total.Count++
		totals[key] = total
	}
	byCurrency := make(map[string]*currencyTotal)
	keys := make([]categoryKey, 0, len(totals))
	for key := range totals {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b categoryKey) int {
		return strings.Compare(a.currency+" "+a.kind+" "+a.id, b.currency+" "+b.kind+" "+b.id)
	})
	round := func(n float64) float64 { return math.Round(n*100) / 100 }
	for _, key := range keys {
		total := totals[key]
		total.CategoryID, total.Type = key.id, key.kind
		total.Name = nameByCategory[key.id]
		if key.id == "" {
			total.Name = "Sin categoría"
		} else if total.Name == "" {
			total.Name = "Categoría no disponible"
		}
		group := byCurrency[key.currency]
		if group == nil {
			group = &currencyTotal{Currency: key.currency}
			byCurrency[key.currency] = group
		}
		if key.kind == "income" {
			group.Income += total.Amount
		} else {
			group.Expenses += total.Amount
		}
		total.Amount = round(total.Amount)
		group.Categories = append(group.Categories, total)
	}
	result := reportResult{dateRange: dates, Currencies: []currencyTotal{}}
	for _, group := range byCurrency {
		group.Net = round(group.Income - group.Expenses)
		group.Income, group.Expenses = round(group.Income), round(group.Expenses)
		result.Currencies = append(result.Currencies, *group)
	}
	slices.SortFunc(result.Currencies, func(a, b currencyTotal) int { return cmp.Compare(a.Currency, b.Currency) })
	return result, nil
}
