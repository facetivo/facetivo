package data

type Handler struct {
	datasets *DatasetService
}

func NewHandler(datasets *DatasetService) *Handler {
	return &Handler{datasets: datasets}
}
