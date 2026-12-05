package demo

import "github.com/google/uuid"

type Room struct {
	ID      uuid.UUID
	Name    string
	Problem string
	Comment string
}

func ID(kind, index byte) uuid.UUID {
	return uuid.UUID{0: 0xc1, 6: 0x40, 8: 0x80, 14: kind, 15: index}
}

func CleanerID() uuid.UUID  { return ID(3, 4) }
func BuildingID() uuid.UUID { return ID(1, 1) }

func Rooms() [3]Room {
	return [3]Room{
		{ID(2, 3), "А-102", "MISSING_SUPPLIES", "Демо: закончилась бумага."},
		{ID(2, 4), "А-103", "FULL_BIN", "Демо: нужно опустошить урну."},
		{ID(2, 5), "А-104", "OTHER", "Демо: протрите стол после занятий."},
	}
}

func RoomIDs() []uuid.UUID {
	rooms := Rooms()
	ids := make([]uuid.UUID, 0, len(rooms))
	for _, room := range rooms {
		ids = append(ids, room.ID)
	}
	return ids
}

func IsRoom(id uuid.UUID) bool {
	for _, room := range Rooms() {
		if room.ID == id {
			return true
		}
	}
	return false
}
