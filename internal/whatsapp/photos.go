package whatsapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"

	"lacak/internal/repository"
)

const maxPhotoBytes = 20 * 1024 * 1024

type boundedFile struct {
	*os.File
	limit int64
}

func (f *boundedFile) Write(p []byte) (int, error) {
	offset, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	if int64(len(p)) > f.limit-offset {
		return 0, errors.New("photo exceeds size limit")
	}
	return f.File.Write(p)
}

func (f *boundedFile) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{f}, r)
}

func (f *boundedFile) WriteAt(p []byte, offset int64) (int, error) {
	if offset < 0 || int64(len(p)) > f.limit-offset {
		return 0, errors.New("photo exceeds size limit")
	}
	return f.File.WriteAt(p, offset)
}

func (f *boundedFile) Truncate(size int64) error {
	if size < 0 || size > f.limit {
		return errors.New("photo exceeds size limit")
	}
	return f.File.Truncate(size)
}

func (r *messageReceiver) photo(evt *events.Message, account, sender string, image *waE2E.ImageMessage, isReport bool) error {
	alt := ""
	if !evt.Info.SenderAlt.IsEmpty() {
		alt = evt.Info.SenderAlt.ToNonAD().String()
	}
	reply := image.GetContextInfo().GetStanzaID()
	if isReport {
		reply = evt.Info.ID
	}
	photo := repository.IncomingPhoto{
		AccountID: account, GroupID: evt.Info.Chat.String(), MessageID: evt.Info.ID,
		Sender: sender, SenderAlt: alt, ReplyID: reply, Timestamp: evt.Info.Timestamp,
	}
	known, err := r.store.PhotoKnown(r.ctx, account, evt.Info.Chat.String(), evt.Info.ID)
	if err != nil {
		return err
	}
	if known {
		return nil
	}
	candidate, err := r.store.HasPhotoCandidate(r.ctx, photo)
	if err != nil || !candidate {
		return err
	}
	if image.GetFileLength() == 0 || image.GetFileLength() > maxPhotoBytes {
		return fmt.Errorf("photo has invalid size")
	}
	file, err := os.CreateTemp("", "lacak-photo-*")
	if err != nil {
		return fmt.Errorf("create temporary photo: %w", err)
	}
	defer func() {
		_ = file.Close()
		if err := os.Remove(file.Name()); err != nil {
			log.Print("failed to remove temporary WhatsApp photo")
		}
	}()
	ctx, cancel := context.WithTimeout(r.ctx, 45*time.Second)
	defer cancel()
	download := r.downloadPhoto
	if download == nil {
		download = func(ctx context.Context, image *waE2E.ImageMessage, dst whatsmeow.File) error {
			return r.wa.DownloadToFile(ctx, image, dst)
		}
	}
	if err := download(ctx, image, &boundedFile{File: file, limit: maxPhotoBytes + 32}); err != nil {
		return fmt.Errorf("download photo: %w", err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxPhotoBytes+1))
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > maxPhotoBytes || uint64(len(data)) != image.GetFileLength() {
		return errors.New("photo size does not match metadata")
	}
	mime := http.DetectContentType(data)
	if (mime != "image/jpeg" && mime != "image/png" && mime != "image/webp") || mime != image.GetMimetype() {
		return errors.New("photo MIME mismatch or unsupported format")
	}
	sum := sha256.Sum256(data)
	photo.MIME, photo.SHA256, photo.Content = mime, hex.EncodeToString(sum[:]), data
	return r.store.SavePhoto(r.ctx, photo)
}
