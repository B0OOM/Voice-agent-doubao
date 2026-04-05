package rtc

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"sort"
	"time"
)

const (
	version                = "001"
	privPublishStream      = 0
	privPublishAudioStream = 1
	privPublishVideoStream = 2
	privPublishDataStream  = 3
	privSubscribeStream    = 4
)

func GenerateToken(appID, appKey, roomID, userID string, ttlSeconds int64) (string, int64, error) {
	issuedAt := time.Now().Unix()
	expireAt := issuedAt + ttlSeconds

	nonce, err := randomUint32()
	if err != nil {
		return "", 0, err
	}

	privileges := map[uint16]uint32{
		privPublishStream:      uint32(expireAt),
		privPublishAudioStream: uint32(expireAt),
		privPublishVideoStream: uint32(expireAt),
		privPublishDataStream:  uint32(expireAt),
		privSubscribeStream:    uint32(expireAt),
	}

	message := &bytes.Buffer{}
	writeUint32(message, nonce)
	writeUint32(message, uint32(issuedAt))
	writeUint32(message, uint32(expireAt))
	writeString(message, roomID)
	writeString(message, userID)
	writeTreeMapUInt32(message, privileges)

	signature := hmacSHA256(appKey, message.Bytes())

	content := &bytes.Buffer{}
	writeBytes(content, message.Bytes())
	writeBytes(content, signature)

	return version + appID + base64.StdEncoding.EncodeToString(content.Bytes()), expireAt, nil
}

func randomUint32() (uint32, error) {
	var nonce uint32
	if err := binary.Read(rand.Reader, binary.LittleEndian, &nonce); err != nil {
		return 0, err
	}
	return nonce, nil
}

func hmacSHA256(key string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(body)
	return mac.Sum(nil)
}

func writeUint16(buffer *bytes.Buffer, value uint16) {
	_ = binary.Write(buffer, binary.LittleEndian, value)
}

func writeUint32(buffer *bytes.Buffer, value uint32) {
	_ = binary.Write(buffer, binary.LittleEndian, value)
}

func writeBytes(buffer *bytes.Buffer, value []byte) {
	writeUint16(buffer, uint16(len(value)))
	buffer.Write(value)
}

func writeString(buffer *bytes.Buffer, value string) {
	writeBytes(buffer, []byte(value))
}

func writeTreeMapUInt32(buffer *bytes.Buffer, values map[uint16]uint32) {
	keys := make([]int, 0, len(values))
	for key := range values {
		keys = append(keys, int(key))
	}
	sort.Ints(keys)

	writeUint16(buffer, uint16(len(keys)))
	for _, key := range keys {
		writeUint16(buffer, uint16(key))
		writeUint32(buffer, values[uint16(key)])
	}
}
