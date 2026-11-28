package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/agnathor/finances-go/internal/domain"
	"github.com/agnathor/finances-go/internal/interfaces/api/dto"
)

type emptyInput struct{}

type accountsResult struct {
	Accounts []dto.AccountResponse `json:"accounts"`
}

type categoriesResult struct {
	Categories []dto.CategoryResponse `json:"categories"`
}

type dateRange struct {
	Start string `json:"start_date" jsonschema:"Fecha inicial inclusiva en formato YYYY-MM-DD"`
	End   string `json:"end_date" jsonschema:"Fecha final inclusiva en formato YYYY-MM-DD"`
}

func (r dateRange) validate() error {
	start, startErr := time.Parse(time.DateOnly, r.Start)
	end, endErr := time.Parse(time.DateOnly, r.End)
	if startErr != nil || endErr != nil || end.Before(start) {
		return errors.New("indica un rango válido de fechas YYYY-MM-DD")
	}
	return nil
}

type listInput struct {
	dateRange
	AccountID string `json:"account_id,omitempty" jsonschema:"ID opcional de la cuenta"`
	Type      string `json:"type,omitempty" jsonschema:"Tipo opcional: income, expense, transfer o informational"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Máximo de movimientos devueltos entre 1 y 100; por defecto 25"`
}

type listResult struct {
	Transactions []dto.TransactionResponse `json:"transactions"`
	Total        int                       `json:"total_matching"`
}

type categoryInput struct {
	Name string `json:"name" jsonschema:"Nombre de la nueva categoría"`
	Type string `json:"type" jsonschema:"income para ingresos o expense para gastos"`
}

func categoryType(kind string) bool {
	return kind == "income" || kind == "expense"
}

func transactionType(kind string) bool {
	return categoryType(kind) || kind == "transfer" || kind == "informational"
}

func newServer(api *apiClient) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "finai", Version: "1.0.0"}, nil)
	addTool(server, "listar_cuentas", "Consulta las cuentas de Finai, sus identificadores, saldos, monedas y estado de archivo.", true,
		func(ctx context.Context, _ emptyInput) (accountsResult, error) {
			accounts, err := api.accounts(ctx)
			return accountsResult{Accounts: accounts}, err
		})
	addTool(server, "listar_categorias", "Consulta las categorías de ingreso y gasto disponibles en Finai.", true,
		func(ctx context.Context, _ emptyInput) (categoriesResult, error) {
			categories, err := api.categories(ctx)
			return categoriesResult{Categories: categories}, err
		})
	addTool(server, "listar_movimientos", "Consulta los movimientos más recientes del rango indicado, con filtro opcional por tipo y cuenta.", true, api.listTransactions)
	addTool(server, "sugerir_categorias", "Busca categorías existentes por nombre y por descripciones de movimientos similares del último año. Devuelve la evidencia de cada sugerencia.", true, api.suggestCategories)
	addTool(server, "reporte_financiero", "Resume ingresos, gastos y flujo neto del periodo por moneda, con desglose por categoría. Las transferencias y los movimientos informativos quedan fuera de los totales.", true, api.report)
	addTool(server, "crear_categoria", "Crea una categoría de ingreso o gasto cuando el usuario lo pide.", false, api.createCategory)
	addTool(server, "registrar_movimiento", "Guarda un movimiento cuando el usuario lo pide. Usa IDs obtenidos de listar_cuentas y listar_categorias. Si faltan datos requeridos, pídelos antes de registrar.", false, api.createTransaction)
	return server
}

func addTool[I, O any](server *mcp.Server, name, description string, readOnly bool, handler func(context.Context, I) (O, error)) {
	destructive := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: &destructive},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input I) (*mcp.CallToolResult, O, error) {
		output, err := handler(ctx, input)
		return nil, output, err
	})
}

func (a *apiClient) listTransactions(ctx context.Context, input listInput) (listResult, error) {
	if err := input.validate(); err != nil {
		return listResult{}, err
	}
	if input.Type != "" && !transactionType(input.Type) {
		return listResult{}, errors.New("tipo de movimiento inválido")
	}
	if input.Limit == 0 {
		input.Limit = 25
	}
	if input.Limit < 1 || input.Limit > 100 {
		return listResult{}, errors.New("limit debe estar entre 1 y 100")
	}
	transactions, err := a.transactions(ctx, input.dateRange)
	result := listResult{Transactions: []dto.TransactionResponse{}}
	for _, tx := range transactions {
		if input.Type != "" && tx.Type != input.Type {
			continue
		}
		if input.AccountID != "" && tx.AccountID != input.AccountID &&
			(tx.ToAccountID == nil || *tx.ToAccountID != input.AccountID) {
			continue
		}
		result.Total++
		if len(result.Transactions) < input.Limit {
			result.Transactions = append(result.Transactions, tx)
		}
	}
	return result, err
}

func (a *apiClient) createCategory(ctx context.Context, input categoryInput) (dto.CategoryResponse, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || !categoryType(input.Type) {
		return dto.CategoryResponse{}, errors.New("indica un nombre y un tipo income o expense")
	}
	payload := dto.CreateCategoryRequest{Name: name, Type: domain.CategoryType(input.Type), Color: "#f43f5e", Icon: "tag"}
	if input.Type == "income" {
		payload.Color = "#10b981"
	}
	var created dto.CategoryResponse
	err := a.do(ctx, http.MethodPost, "/categories", payload, &created)
	return created, err
}

type movementInput struct {
	AccountID   string   `json:"account_id" jsonschema:"ID de la cuenta de origen"`
	ToAccountID *string  `json:"to_account_id,omitempty" jsonschema:"ID de la cuenta de destino, requerido para transferencias"`
	CategoryID  *string  `json:"category_id,omitempty" jsonschema:"ID opcional de una categoría existente del mismo tipo"`
	Type        string   `json:"type" jsonschema:"income, expense, transfer o informational"`
	Amount      *float64 `json:"amount,omitempty" jsonschema:"Monto positivo en la moneda de la cuenta; omitir para movimientos informativos"`
	Description string   `json:"description" jsonschema:"Descripción del movimiento"`
	Notes       *string  `json:"notes,omitempty" jsonschema:"Notas opcionales"`
	Date        string   `json:"date" jsonschema:"Fecha local del movimiento en formato YYYY-MM-DD"`
}

func (a *apiClient) createTransaction(ctx context.Context, input movementInput) (dto.TransactionResponse, error) {
	description := strings.TrimSpace(input.Description)
	if !transactionType(input.Type) || description == "" {
		return dto.TransactionResponse{}, errors.New("indica una descripción y un tipo de movimiento válido")
	}
	if _, err := time.Parse(time.DateOnly, input.Date); err != nil {
		return dto.TransactionResponse{}, errors.New("indica la fecha del movimiento en formato YYYY-MM-DD")
	}
	amount := 0.0
	if input.Amount != nil {
		amount = *input.Amount
	}
	if (input.Type == "informational" && amount != 0) || (input.Type != "informational" && amount <= 0) {
		return dto.TransactionResponse{}, errors.New("el monto debe ser positivo en movimientos financieros y cero en informativos")
	}
	if input.Type == "transfer" {
		if input.ToAccountID == nil || *input.ToAccountID == input.AccountID {
			return dto.TransactionResponse{}, errors.New("la transferencia requiere una cuenta de destino distinta")
		}
	} else if input.ToAccountID != nil {
		return dto.TransactionResponse{}, errors.New("la cuenta de destino se usa en transferencias")
	}

	accounts, err := a.accounts(ctx)
	if err != nil {
		return dto.TransactionResponse{}, err
	}
	active := func(id string) bool {
		return slices.ContainsFunc(accounts, func(account dto.AccountResponse) bool {
			return account.ID == id && !account.Archived
		})
	}
	if !active(input.AccountID) || (input.ToAccountID != nil && !active(*input.ToAccountID)) {
		return dto.TransactionResponse{}, errors.New("selecciona cuentas activas de listar_cuentas")
	}
	if input.CategoryID != nil {
		if !categoryType(input.Type) {
			return dto.TransactionResponse{}, errors.New("las categorías corresponden a ingresos y gastos")
		}
		categories, err := a.categories(ctx)
		if err != nil {
			return dto.TransactionResponse{}, err
		}
		if !slices.ContainsFunc(categories, func(category dto.CategoryResponse) bool {
			return category.ID == *input.CategoryID && string(category.Type) == input.Type
		}) {
			return dto.TransactionResponse{}, errors.New("selecciona una categoría del mismo tipo de listar_categorias")
		}
	}
	payload := dto.CreateTransactionRequest{
		AccountID: input.AccountID, ToAccountID: input.ToAccountID, CategoryID: input.CategoryID,
		Type: input.Type, Amount: amount, Description: description, Notes: input.Notes, Date: input.Date,
	}
	var created dto.TransactionResponse
	err = a.do(ctx, http.MethodPost, "/transactions", payload, &created)
	return created, err
}
