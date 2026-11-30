package persistence

import (
	"context"
	"database/sql"
	"log/slog"

	"savicar-api/internal/domain/chartreport"
)

type ChartReportRepository struct {
	db  *sql.DB
	log *slog.Logger
}

func NewChartReportRepository(db *sql.DB) *ChartReportRepository {
	return &ChartReportRepository{
		db:  db,
		log: slog.Default().WithGroup("repository.chartreport"),
	}
}

func (r *ChartReportRepository) OrdersByMake(ctx context.Context, dateFrom, dateTo string) ([]chartreport.MakeCount, error) {
	query := `
		SELECT COALESCE(mk.ID_MAKE, 0) AS id_make, COALESCE(mk.NAME, 'Sem marca') AS make_name, COUNT(*) AS orders
		FROM SERVICE_ORDER so
		LEFT JOIN CUSTOMER_MODEL cm ON cm.ID_CUSTOMER_MODEL = so.ID_CUSTOMER_MODEL
		LEFT JOIN MODEL m ON m.ID_MODEL = cm.ID_MODEL
		LEFT JOIN MAKE mk ON mk.ID_MAKE = m.ID_MAKE
		WHERE (? = '' OR DATE(so.DATE_TIME_IN) >= ?)
		  AND (? = '' OR DATE(so.DATE_TIME_IN) <= ?)
		GROUP BY id_make, make_name
		ORDER BY orders DESC, make_name`

	rows, err := r.db.QueryContext(ctx, query, dateFrom, dateFrom, dateTo, dateTo)
	if err != nil {
		r.log.ErrorContext(ctx, "OrdersByMake failed", slog.String("date_from", dateFrom), slog.String("date_to", dateTo), slog.Any("error", err))
		return nil, err
	}
	defer rows.Close()

	result := []chartreport.MakeCount{}
	for rows.Next() {
		var mc chartreport.MakeCount
		if err := rows.Scan(&mc.IDMake, &mc.Make, &mc.Orders); err != nil {
			return nil, err
		}
		result = append(result, mc)
	}
	return result, rows.Err()
}

// OrdersByModel counts service orders per vehicle model within one make (idMake 0 = orders without a make).
func (r *ChartReportRepository) OrdersByModel(ctx context.Context, idMake int, dateFrom, dateTo string) ([]chartreport.ModelCount, error) {
	query := `
		SELECT COALESCE(m.ID_MODEL, 0) AS id_model,
		       COALESCE(NULLIF(CONCAT_WS(' ', m.NAME, NULLIF(m.VERSION, '')), ''), 'Sem modelo') AS model_name,
		       COUNT(*) AS orders
		FROM SERVICE_ORDER so
		LEFT JOIN CUSTOMER_MODEL cm ON cm.ID_CUSTOMER_MODEL = so.ID_CUSTOMER_MODEL
		LEFT JOIN MODEL m ON m.ID_MODEL = cm.ID_MODEL
		WHERE COALESCE(m.ID_MAKE, 0) = ?
		  AND (? = '' OR DATE(so.DATE_TIME_IN) >= ?)
		  AND (? = '' OR DATE(so.DATE_TIME_IN) <= ?)
		GROUP BY id_model, model_name
		ORDER BY orders DESC, model_name`

	rows, err := r.db.QueryContext(ctx, query, idMake, dateFrom, dateFrom, dateTo, dateTo)
	if err != nil {
		r.log.ErrorContext(ctx, "OrdersByModel failed", slog.Int("id_make", idMake), slog.Any("error", err))
		return nil, err
	}
	defer rows.Close()

	result := []chartreport.ModelCount{}
	for rows.Next() {
		var mc chartreport.ModelCount
		if err := rows.Scan(&mc.IDModel, &mc.Model, &mc.Orders); err != nil {
			return nil, err
		}
		result = append(result, mc)
	}
	return result, rows.Err()
}

// OrdersByPeriod counts service orders per day or month of DATE_TIME_IN. Buckets without orders are not returned.
func (r *ChartReportRepository) OrdersByPeriod(ctx context.Context, byMonth bool, dateFrom, dateTo string) ([]chartreport.PeriodCount, error) {
	format := "%Y-%m-%d"
	if byMonth {
		format = "%Y-%m"
	}
	query := `
		SELECT DATE_FORMAT(so.DATE_TIME_IN, '` + format + `') AS period, COUNT(*) AS orders
		FROM SERVICE_ORDER so
		WHERE so.DATE_TIME_IN IS NOT NULL
		  AND (? = '' OR DATE(so.DATE_TIME_IN) >= ?)
		  AND (? = '' OR DATE(so.DATE_TIME_IN) <= ?)
		GROUP BY period
		ORDER BY period`

	rows, err := r.db.QueryContext(ctx, query, dateFrom, dateFrom, dateTo, dateTo)
	if err != nil {
		r.log.ErrorContext(ctx, "OrdersByPeriod failed", slog.Bool("by_month", byMonth), slog.Any("error", err))
		return nil, err
	}
	defer rows.Close()

	result := []chartreport.PeriodCount{}
	for rows.Next() {
		var pc chartreport.PeriodCount
		if err := rows.Scan(&pc.Period, &pc.Orders); err != nil {
			return nil, err
		}
		result = append(result, pc)
	}
	return result, rows.Err()
}

const chartCustomerName = `COALESCE(NULLIF(c.INDIVIDUAL_NAME, ''), NULLIF(c.TRADE_NAME, ''), NULLIF(c.LEGAL_NAME, ''), '')`

// OrdersByCar counts service orders per customer vehicle of one model (idModel 0 = orders without a model).
func (r *ChartReportRepository) OrdersByCar(ctx context.Context, idModel int, dateFrom, dateTo string) ([]chartreport.CarCount, error) {
	query := `
		SELECT COALESCE(cm.ID_CUSTOMER_MODEL, 0) AS id_cm,
		       COALESCE(cm.PLATE, '') AS plate,
		       COALESCE(cm.COLOR, '') AS color,
		       MAX(` + chartCustomerName + `) AS customer_name,
		       COUNT(*) AS orders
		FROM SERVICE_ORDER so
		LEFT JOIN CUSTOMER_MODEL cm ON cm.ID_CUSTOMER_MODEL = so.ID_CUSTOMER_MODEL
		LEFT JOIN CUSTOMER c ON c.ID_CUSTOMER = cm.ID_CUSTOMER
		WHERE COALESCE(cm.ID_MODEL, 0) = ?
		  AND (? = '' OR DATE(so.DATE_TIME_IN) >= ?)
		  AND (? = '' OR DATE(so.DATE_TIME_IN) <= ?)
		GROUP BY id_cm, plate, color
		ORDER BY orders DESC, plate`

	rows, err := r.db.QueryContext(ctx, query, idModel, dateFrom, dateFrom, dateTo, dateTo)
	if err != nil {
		r.log.ErrorContext(ctx, "OrdersByCar failed", slog.Int("id_model", idModel), slog.Any("error", err))
		return nil, err
	}
	defer rows.Close()

	result := []chartreport.CarCount{}
	for rows.Next() {
		var cc chartreport.CarCount
		var customer sql.NullString
		if err := rows.Scan(&cc.IDCustomerModel, &cc.Plate, &cc.Color, &customer, &cc.Orders); err != nil {
			return nil, err
		}
		cc.CustomerName = customer.String
		result = append(result, cc)
	}
	return result, rows.Err()
}

// OrdersOfCar lists the service orders of one customer vehicle, newest first.
func (r *ChartReportRepository) OrdersOfCar(ctx context.Context, idCustomerModel int, dateFrom, dateTo string) ([]chartreport.OrderBrief, error) {
	query := `
		SELECT so.ID_ORDER,
		       COALESCE(DATE_FORMAT(so.DATE_TIME_IN, '%Y-%m-%d %H:%i'), '') AS date_in,
		       COALESCE(so.STATUS, 0),
		       ` + chartCustomerName + ` AS customer_name,
		       COALESCE(so.FINAL_AMOUNT, 0)
		FROM SERVICE_ORDER so
		LEFT JOIN CUSTOMER c ON c.ID_CUSTOMER = so.ID_CUSTOMER
		WHERE COALESCE(so.ID_CUSTOMER_MODEL, 0) = ?
		  AND (? = '' OR DATE(so.DATE_TIME_IN) >= ?)
		  AND (? = '' OR DATE(so.DATE_TIME_IN) <= ?)
		ORDER BY so.DATE_TIME_IN DESC, so.ID_ORDER DESC`

	rows, err := r.db.QueryContext(ctx, query, idCustomerModel, dateFrom, dateFrom, dateTo, dateTo)
	if err != nil {
		r.log.ErrorContext(ctx, "OrdersOfCar failed", slog.Int("id_customer_model", idCustomerModel), slog.Any("error", err))
		return nil, err
	}
	defer rows.Close()

	result := []chartreport.OrderBrief{}
	for rows.Next() {
		var ob chartreport.OrderBrief
		if err := rows.Scan(&ob.IDOrder, &ob.DateTimeIn, &ob.Status, &ob.CustomerName, &ob.FinalAmount); err != nil {
			return nil, err
		}
		result = append(result, ob)
	}
	return result, rows.Err()
}
