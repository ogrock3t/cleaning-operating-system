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

// Campus fixtures use stable identifiers and public tokens for README test links.
type Campus struct {
	Index      byte
	Name       string
	Cleaners   [2]Cleaner
	AdminLogin string
	Restrooms  [2]Restroom
}

type Cleaner struct {
	Index byte
	Login string
	Name  string
}

type Restroom struct {
	Index byte
	Name  string
	Token string
}

func Campuses() [2]Campus {
	return [2]Campus{
		{1, "Кронверкский проспект, 49", [2]Cleaner{
			{4, "cleaner@test.ru", "Анна Иванова"},
			{5, "cleaner2.kron@test.ru", "Мария Петрова"},
		}, "admin.kron@test.ru", [2]Restroom{
			{10, "Туалет женский", "wQAAAAAAQACAAAAAAAACCg"},
			{11, "Туалет мужской", "wQAAAAAAQACAAAAAAAACCw"},
		}},
		{2, "Улица Ломоносова, 9", [2]Cleaner{
			{6, "cleaner1.lomo@test.ru", "Елена Смирнова"},
			{7, "cleaner2.lomo@test.ru", "Ольга Соколова"},
		}, "admin.lomo@test.ru", [2]Restroom{
			{12, "Туалет женский", "wQAAAAAAQACAAAAAAAACDA"},
			{13, "Туалет мужской", "wQAAAAAAQACAAAAAAAACDQ"},
		}},
	}
}

func IsCleaner(userID, buildingID uuid.UUID) bool {
	for _, campus := range Campuses() {
		if buildingID != ID(1, campus.Index) {
			continue
		}
		for _, cleaner := range campus.Cleaners {
			if userID == ID(3, cleaner.Index) {
				return true
			}
		}
	}
	return false
}
