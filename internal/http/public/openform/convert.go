package openform

import (
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type problemOption struct {
	Value report.ProblemType `json:"value"`
	Label string             `json:"label"`
}

type page struct {
	Title, Message string
	Form           *formProps
}

type formProps struct {
	Room       string          `json:"room"`
	Building   string          `json:"building"`
	Floor      string          `json:"floor"`
	Action     string          `json:"action"`
	Key        string          `json:"key"`
	MaxComment int             `json:"maxComment"`
	Problems   []problemOption `json:"problems"`
}

func formPage(room model.QRLocation, token, key string) page {
	return page{
		Title: "Заявка на уборку",
		Form: &formProps{
			Room: room.Room, Building: room.BuildingName, Floor: room.Floor,
			Action: "/api/v1/public/qr/" + token + "/reports",
			Key:    key, MaxComment: report.MaxCommentLength,
			Problems: []problemOption{
				{report.MissingSupplies, "Нет бумаги"},
				{report.FullBin, "Переполнена урна"},
				{report.WetFloor, "Мокрый пол"},
				{report.Other, "Другое"},
			},
		},
	}
}
