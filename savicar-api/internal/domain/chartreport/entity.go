package chartreport

import "context"

// MakeCount is the number of service orders for a vehicle make (IDMake 0 = orders without a make).
type MakeCount struct {
	IDMake int    `json:"id_make"`
	Make   string `json:"make"`
	Orders int    `json:"orders"`
}

// ModelCount is the number of service orders for a vehicle model of a make.
type ModelCount struct {
	IDModel int    `json:"id_model"`
	Model   string `json:"model"`
	Orders  int    `json:"orders"`
}

// CarCount is the number of service orders of one customer vehicle (IDCustomerModel 0 = orders without a vehicle).
type CarCount struct {
	IDCustomerModel int    `json:"id_customer_model"`
	Plate           string `json:"plate"`
	Color           string `json:"color"`
	CustomerName    string `json:"customer_name"`
	Orders          int    `json:"orders"`
}

// OrderBrief is a short service order summary used to open the order from a chart.
type OrderBrief struct {
	IDOrder      int     `json:"id_order"`
	DateTimeIn   string  `json:"date_time_in"`
	Status       int     `json:"status"`
	CustomerName string  `json:"customer_name"`
	FinalAmount  float64 `json:"final_amount"`
}

// PeriodCount is the number of service orders opened in a period bucket (Period is YYYY-MM-DD or YYYY-MM).
type PeriodCount struct {
	Period string `json:"period"`
	Orders int    `json:"orders"`
}

// Repository reads aggregated data for the charts screen.
// Empty dateFrom/dateTo leave that side of the period open.
type Repository interface {
	OrdersByMake(ctx context.Context, dateFrom, dateTo string) ([]MakeCount, error)
	OrdersByModel(ctx context.Context, idMake int, dateFrom, dateTo string) ([]ModelCount, error)
	// OrdersByCar counts service orders per customer vehicle of a model (idModel 0 = orders without a model).
	OrdersByCar(ctx context.Context, idModel int, dateFrom, dateTo string) ([]CarCount, error)
	// OrdersOfCar lists the service orders of one customer vehicle (idCustomerModel 0 = orders without a vehicle).
	OrdersOfCar(ctx context.Context, idCustomerModel int, dateFrom, dateTo string) ([]OrderBrief, error)
	// OrdersByPeriod counts service orders per day (byMonth false) or per month (byMonth true), ordered by date.
	OrdersByPeriod(ctx context.Context, byMonth bool, dateFrom, dateTo string) ([]PeriodCount, error)
}
