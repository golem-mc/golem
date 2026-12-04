package protocol

import (
	"crypto/md5"

	"github.com/google/uuid"
)

func OfflineUUID(name string) uuid.UUID {
	u := uuid.UUID(md5.Sum([]byte("OfflinePlayer:" + name)))
	u[6] = u[6]&0x0F | 0x30
	u[8] = u[8]&0x3F | 0x80
	return u
}
