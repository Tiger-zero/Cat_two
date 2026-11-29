package api

import (
	"fmt"
	"io"
	"strings"

	"github.com/lithammer/shortuuid/v4"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/usememos/memos/core/memoexport"
	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func (i *memoImporter) verifyArchiveAttachment(entry *memoexport.Attachment) error {
	stream, err := i.archive.OpenAttachment(entry)
	if err != nil {
		return err
	}
	defer stream.Close()
	_, err = io.Copy(io.Discard, stream)
	return err
}

// A restore verifies the archived object and preserves its exact bytes. Unlike
// an upload, it must not reprocess a previously stored JPEG.
func (i *memoImporter) stageImportedAttachment(entry *memoexport.Attachment, file *store.Attachment) error {
	stream, err := i.archive.OpenAttachment(entry)
	if err != nil {
		return err
	}
	defer stream.Close()
	assets, err := store.OpenAttachmentDirectory(i.service.Profile.Data)
	if err != nil {
		return err
	}
	defer assets.Close()
	name, _, err := store.StageAttachmentFile(i.ctx, assets, stream)
	if err != nil {
		return err
	}
	defer assets.Remove(name)
	if (file.Type == "image/jpeg" || file.Type == "image/jpg") && file.Payload.GetMotionMedia() == nil {
		staged, err := assets.Open(name)
		if err != nil {
			return err
		}
		err = detectAndroidMotionPhoto(staged, file)
		_ = staged.Close()
		if err != nil {
			return err
		}
	}
	return publishStagedAttachment(i.ctx, assets, name, file)
}

func (i *memoImporter) importedFile(entry *memoexport.Attachment, uid string, groups map[string]string, remapGroups bool) (*store.Attachment, error) {
	mimeType, ok := normalizeMimeType(entry.Type)
	if !ok || !validateFilename(entry.Filename) {
		return nil, errors.New("invalid attachment filename or media type")
	}
	file := &store.Attachment{UID: uid, CreatorID: i.user.ID, Filename: entry.Filename, Type: mimeType, Size: entry.Size}
	if entry.ExternalLink != "" {
		file.StorageType = storepb.AttachmentStorageType_EXTERNAL
		file.Reference = entry.ExternalLink
	}
	if len(entry.MediaMetadata) != 0 {
		metadata := &apipb.MediaMetadata{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(entry.MediaMetadata, metadata); err != nil {
			i.warn("", fmt.Sprintf("attachment %s: media metadata was not understood and was dropped", entry.UID))
		} else if stored, err := validateClientMediaMetadata(metadata, mimeType); err != nil {
			i.warn("", fmt.Sprintf("attachment %s: media metadata was rejected and dropped: %v", entry.UID, err))
		} else if stored != nil {
			file.Payload = ensureAttachmentPayload(file.Payload)
			file.Payload.MediaMetadata = stored
		}
	}
	if len(entry.MotionMedia) != 0 {
		motion := &apipb.MotionMedia{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(entry.MotionMedia, motion); err != nil {
			return nil, errors.Wrap(err, "invalid motion photo metadata")
		}
		if motion.Family == apipb.MotionMediaFamily_ANDROID_MOTION_PHOTO {
			// Validate Android container metadata against the bytes, including
			// exports from before the ZIP format carried a motionMedia field.
			if motion.Role != apipb.MotionMediaRole_CONTAINER || (mimeType != "image/jpeg" && mimeType != "image/jpg") {
				return nil, errors.New("invalid motion photo container")
			}
		} else {
			stored, err := validateClientMotionMedia(motion, uid)
			if err != nil {
				return nil, err
			}
			if (stored.Role == storepb.MotionMediaRole_STILL && !strings.HasPrefix(mimeType, "image/")) ||
				(stored.Role == storepb.MotionMediaRole_VIDEO && !strings.HasPrefix(mimeType, "video/")) {
				return nil, errors.New("Live Photo role does not match the attachment type")
			}
			if remapGroups {
				group := groups[stored.GroupId]
				if group == "" {
					group = shortuuid.New()
					groups[stored.GroupId] = group
				}
				stored.GroupId = group
			}
			file.Payload = ensureAttachmentPayload(file.Payload)
			file.Payload.MotionMedia = stored
		}
	}
	return file, nil
}

func (i *memoImporter) storeAttachment(entry *memoexport.Attachment, uid string, groups map[string]string, remapGroups bool) (string, error) {
	file, err := i.importedFile(entry, uid, groups, remapGroups)
	if err != nil {
		return "", err
	}
	if entry.Path != "" {
		if err := i.stageImportedAttachment(entry, file); err != nil {
			return "", err
		}
	}
	attachment, err := i.service.persistAttachment(i.ctx, file)
	if err != nil {
		return "", err
	}
	return attachment.Name, nil
}

// The staged file is installed only by the memo transaction, after all of the
// record's objects and references have been validated.
func (i *memoImporter) prepareAttachmentRestore(entry *memoexport.Attachment, previous *store.Attachment, groups map[string]string) (*store.Attachment, error) {
	file, err := i.importedFile(entry, previous.UID, groups, false)
	if err != nil {
		return nil, err
	}
	file.ID = previous.ID
	if entry.Path == "" {
		return changedImportedFile(previous, file), nil
	}
	if previous.StorageType == storepb.AttachmentStorageType_LOCAL && file.Size == previous.Size {
		if digest, err := i.storedAttachmentDigest(previous); err == nil && digest == entry.SHA256 {
			if err := i.verifyArchiveAttachment(entry); err != nil {
				return nil, err
			}
			if motion := previous.Payload.GetMotionMedia(); file.Payload.GetMotionMedia() == nil && isAndroidMotionContainer(motion) {
				file.Payload = ensureAttachmentPayload(file.Payload)
				file.Payload.MotionMedia = motion
			}
			file.Reference, file.StorageType = previous.Reference, previous.StorageType
			return changedImportedFile(previous, file), nil
		}
	}
	if err := i.stageImportedAttachment(entry, file); err != nil {
		return nil, err
	}
	return file, nil
}

func changedImportedFile(previous, next *store.Attachment) *store.Attachment {
	if previous.StorageType == next.StorageType && previous.Reference == next.Reference &&
		previous.Filename == next.Filename && previous.Type == next.Type && previous.Size == next.Size &&
		proto.Equal(ensureAttachmentPayload(previous.Payload), ensureAttachmentPayload(next.Payload)) {
		return nil
	}
	return next
}
