package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	appchartreport "savicar-api/internal/application/chartreport"
)

type ChartReportHandler struct {
	svc *appchartreport.Service
}

func NewChartReportHandler(svc *appchartreport.Service) *ChartReportHandler {
	return &ChartReportHandler{svc: svc}
}

func (h *ChartReportHandler) RegisterRoutes(r gin.IRouter) {
	r.GET("/reports/charts/orders-by-make", h.ordersByMake)
	r.GET("/reports/charts/orders-by-model", h.ordersByModel)
	r.GET("/reports/charts/orders-by-car", h.ordersByCar)
	r.GET("/reports/charts/orders-of-car", h.ordersOfCar)
	r.GET("/reports/charts/orders-by-period", h.ordersByPeriod)
}

// @Summary     Service orders count per vehicle make
// @Tags        reports
// @Produce     json
// @Param       date_from query string false "Start date YYYY-MM-DD"
// @Param       date_to   query string false "End date YYYY-MM-DD"
// @Success     200  {array}  chartreport.MakeCount
// @Failure     400  {object} map[string]string
// @Failure     500  {object} map[string]string
// @Router      /reports/charts/orders-by-make [get]
func (h *ChartReportHandler) ordersByMake(c *gin.Context) {
	dateFrom, dateTo := c.Query("date_from"), c.Query("date_to")
	for _, d := range []string{dateFrom, dateTo} {
		if d == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dates must be YYYY-MM-DD"})
			return
		}
	}
	data, err := h.svc.OrdersByMake(c.Request.Context(), dateFrom, dateTo)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}

// @Summary     Service orders count per vehicle model of a make
// @Tags        reports
// @Produce     json
// @Param       id_make   query int    true  "Make id (0 = orders without a make)"
// @Param       date_from query string false "Start date YYYY-MM-DD"
// @Param       date_to   query string false "End date YYYY-MM-DD"
// @Success     200  {array}  chartreport.ModelCount
// @Failure     400  {object} map[string]string
// @Failure     500  {object} map[string]string
// @Router      /reports/charts/orders-by-model [get]
func (h *ChartReportHandler) ordersByModel(c *gin.Context) {
	idMake, err := strconv.Atoi(c.Query("id_make"))
	if err != nil || idMake < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id_make query param required"})
		return
	}
	dateFrom, dateTo := c.Query("date_from"), c.Query("date_to")
	for _, d := range []string{dateFrom, dateTo} {
		if d == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dates must be YYYY-MM-DD"})
			return
		}
	}
	data, err := h.svc.OrdersByModel(c.Request.Context(), idMake, dateFrom, dateTo)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}

// @Summary     Service orders count over time
// @Tags        reports
// @Produce     json
// @Param       group_by  query string false "day or month (default month)"
// @Param       date_from query string false "Start date YYYY-MM-DD"
// @Param       date_to   query string false "End date YYYY-MM-DD"
// @Success     200  {array}  chartreport.PeriodCount
// @Failure     400  {object} map[string]string
// @Failure     500  {object} map[string]string
// @Router      /reports/charts/orders-by-period [get]
func (h *ChartReportHandler) ordersByPeriod(c *gin.Context) {
	groupBy := c.DefaultQuery("group_by", "month")
	if groupBy != "day" && groupBy != "month" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "group_by must be day or month"})
		return
	}
	dateFrom, dateTo := c.Query("date_from"), c.Query("date_to")
	for _, d := range []string{dateFrom, dateTo} {
		if d == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dates must be YYYY-MM-DD"})
			return
		}
	}
	data, err := h.svc.OrdersByPeriod(c.Request.Context(), groupBy == "month", dateFrom, dateTo)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}

// parseChartFilters reads the id (query param idParam) and the optional date period; it writes the 400 itself.
func parseChartFilters(c *gin.Context, idParam string) (id int, dateFrom, dateTo string, ok bool) {
	id, err := strconv.Atoi(c.Query(idParam))
	if err != nil || id < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": idParam + " query param required"})
		return 0, "", "", false
	}
	dateFrom, dateTo = c.Query("date_from"), c.Query("date_to")
	for _, d := range []string{dateFrom, dateTo} {
		if d == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dates must be YYYY-MM-DD"})
			return 0, "", "", false
		}
	}
	return id, dateFrom, dateTo, true
}

// @Summary     Service orders count per customer vehicle of a model
// @Tags        reports
// @Produce     json
// @Param       id_model  query int    true  "Model id (0 = orders without a model)"
// @Param       date_from query string false "Start date YYYY-MM-DD"
// @Param       date_to   query string false "End date YYYY-MM-DD"
// @Success     200  {array}  chartreport.CarCount
// @Failure     400  {object} map[string]string
// @Failure     500  {object} map[string]string
// @Router      /reports/charts/orders-by-car [get]
func (h *ChartReportHandler) ordersByCar(c *gin.Context) {
	idModel, dateFrom, dateTo, ok := parseChartFilters(c, "id_model")
	if !ok {
		return
	}
	data, err := h.svc.OrdersByCar(c.Request.Context(), idModel, dateFrom, dateTo)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}

// @Summary     Service orders of one customer vehicle
// @Tags        reports
// @Produce     json
// @Param       id_customer_model query int    true  "Customer vehicle id (0 = orders without a vehicle)"
// @Param       date_from         query string false "Start date YYYY-MM-DD"
// @Param       date_to           query string false "End date YYYY-MM-DD"
// @Success     200  {array}  chartreport.OrderBrief
// @Failure     400  {object} map[string]string
// @Failure     500  {object} map[string]string
// @Router      /reports/charts/orders-of-car [get]
func (h *ChartReportHandler) ordersOfCar(c *gin.Context) {
	idCM, dateFrom, dateTo, ok := parseChartFilters(c, "id_customer_model")
	if !ok {
		return
	}
	data, err := h.svc.OrdersOfCar(c.Request.Context(), idCM, dateFrom, dateTo)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}
