package openform

import (
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type problemOption struct {
	Value report.ProblemType
	Label string
}

type page struct {
	Title, Message        string
	Room, Building, Floor string
	Action, Key           string
	MaxComment            int
	Problems              []problemOption
}

func formPage(room model.QRLocation, token, key string) page {
	return page{
		Title: "Заявка на уборку", Room: room.Room, Building: room.BuildingName,
		Floor: room.Floor, Action: "/api/v1/public/qr/" + token + "/reports",
		Key: key, MaxComment: report.MaxCommentLength,
		Problems: []problemOption{
			{report.MissingSupplies, "Нет бумаги"},
			{report.FullBin, "Переполнена урна"},
			{report.WetFloor, "Мокрый пол"},
			{report.Other, "Другое"},
		},
	}
}
