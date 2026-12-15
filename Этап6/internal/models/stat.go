package models

// CategoryStat — сумма трат по одной категории
type CategoryStat struct {
	CategoryName string  `json:"category_name"`
	TotalAmount  float64 `json:"total_amount"`
}

// MonthStat — сумма трат по одному месяцу
type MonthStat struct {
	Month       string  `json:"month"`        // формат "YYYY-MM"
	TotalAmount float64 `json:"total_amount"`
}