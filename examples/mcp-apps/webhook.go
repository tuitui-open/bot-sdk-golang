package main

import (
	"crypto/sha1"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io/ioutil"
	"net/http"
	"strconv"
	"time"

	tuitui "github.com/tuitui-open/bot-sdk-golang"
)

func verifyWebhook(id, secret string, headers http.Header, raw []byte) bool {
	timestamp := headers.Get("X-Tuitui-Robot-Timestamp")
	nonce := headers.Get("X-Tuitui-Robot-Nonce")
	checksum := headers.Get("X-Tuitui-Robot-Checksum")
	ms, err := strconv.ParseInt(timestamp, 10, 64)
	now := time.Now().UnixNano() / 1e6
	if headers.Get("X-Tuitui-Robot-Appid") != id || nonce == "" || err != nil || ms < now-300000 || ms > now+300000 {
		return false
	}
	hash := sha1.New()
	hash.Write([]byte(secret + timestamp + nonce))
	hash.Write(raw)
	return subtle.ConstantTimeCompare([]byte(checksum), []byte(hex.EncodeToString(hash.Sum(nil)))) == 1
}

func serveWebhook(id, secret string, receive func(tuitui.EventBody)) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		raw, err := ioutil.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		if !verifyWebhook(id, secret, r.Header, raw) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var body tuitui.EventBody
		if err := json.Unmarshal(raw, &body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		receive(body)
		w.WriteHeader(http.StatusOK)
	})
	server := &http.Server{Addr: "127.0.0.1:8080", Handler: mux, ReadTimeout: 5 * time.Second}
	return server.ListenAndServe()
}
