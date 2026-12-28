package api

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	// Registers the API service descriptors looked up below.
	_ "github.com/usememos/memos/proto/gen/api"
)

// TestPublicMethodsArePublic verifies that methods in PublicMethods are recognized as public.
func TestPublicMethodsArePublic(t *testing.T) {
	publicMethods := []string{
		// Auth Service
		"/memos.api.AuthService/SignIn",
		"/memos.api.AuthService/RefreshToken",
		// Instance Service
		"/memos.api.InstanceService/GetInstanceProfile",
		"/memos.api.InstanceService/GetInstanceSetting",
		"/memos.api.InstanceService/BatchGetInstanceSettings",
		// User Service
		"/memos.api.UserService/CreateUser",
		"/memos.api.UserService/GetUser",
		// Link previews are independent of notes.
		"/memos.api.MemoService/GetLinkMetadata",
		"/memos.api.MemoService/BatchGetLinkMetadata",
	}

	for _, method := range publicMethods {
		t.Run(method, func(t *testing.T) {
			assert.True(t, IsPublicMethod(method), "Expected %s to be public", method)
		})
	}
}

// TestProtectedMethodsRequireAuth verifies that non-public methods are recognized as protected.
func TestProtectedMethodsRequireAuth(t *testing.T) {
	protectedMethods := []string{
		"/memos.api.AttachmentService/UploadAttachment",
		// Auth Service - logout and get current user require auth
		"/memos.api.AuthService/SignOut",
		"/memos.api.AuthService/GetCurrentUser",
		// Instance Service - admin operations
		"/memos.api.InstanceService/UpdateInstanceSetting",
		"/memos.api.InstanceService/TestInstanceEmailSetting",
		"/memos.api.InstanceService/GetConfigurationStatus",
		// User Service - modification operations
		"/memos.api.UserService/ListUsers",
		"/memos.api.UserService/UpdateUser",
		"/memos.api.UserService/DeleteUser",
		// Memo Service - write operations
		"/memos.api.MemoService/CreateMemo",
		"/memos.api.MemoService/UpdateMemo",
		"/memos.api.MemoService/DeleteMemo",
		// Private notes, related resources, and author statistics.
		"/memos.api.MemoService/GetMemo",
		"/memos.api.MemoService/GetMemoVersion",
		"/memos.api.MemoService/ListMemoVersions",
		"/memos.api.MemoService/ListRelatedMemos",
		"/memos.api.MemoService/ListMemos",
		"/memos.api.MemoService/ListMemoComments",
		"/memos.api.MemoService/ListMemoAttachments",
		"/memos.api.MemoService/ListMemoReactions",
		"/memos.api.MemoService/ListMemoRelations",
		"/memos.api.AttachmentService/GetAttachment",
		"/memos.api.UserService/GetUserStats",
		// Attachment Service - write operations
		"/memos.api.AttachmentService/CreateAttachment",
		"/memos.api.AttachmentService/DeleteAttachment",
	}

	for _, method := range protectedMethods {
		t.Run(method, func(t *testing.T) {
			assert.False(t, IsPublicMethod(method), "Expected %s to require auth", method)
		})
	}
}

// TestUnknownMethodsRequireAuth verifies that unknown methods default to requiring auth.
func TestUnknownMethodsRequireAuth(t *testing.T) {
	unknownMethods := []string{
		"/unknown.Service/Method",
		"/memos.api.UnknownService/Method",
		"",
		"invalid",
	}

	for _, method := range unknownMethods {
		t.Run(method, func(t *testing.T) {
			assert.False(t, IsPublicMethod(method), "Unknown method %q should require auth", method)
		})
	}
}

// TestAuthBootstrapMethodsAreSubsetOfPublic verifies every auth-bootstrap method is
// also a public method. A bootstrap method that wasn't public would be rejected before
// the private-instance check runs, breaking sign-in on a private instance.
func TestAuthBootstrapMethodsAreSubsetOfPublic(t *testing.T) {
	for method := range AuthBootstrapMethods {
		t.Run(method, func(t *testing.T) {
			assert.True(t, IsPublicMethod(method), "auth-bootstrap method %s must also be a public method", method)
		})
	}
}

// TestAuthBootstrapClassification verifies which endpoints remain reachable by
// anonymous callers when the instance access mode is PRIVATE.
func TestAuthBootstrapClassification(t *testing.T) {
	// Reachable while private: sign-in flow, registration, and instance metadata.
	bootstrap := []string{
		"/memos.api.AuthService/SignIn",
		"/memos.api.AuthService/RefreshToken",
		"/memos.api.UserService/CreateUser",
		"/memos.api.InstanceService/GetInstanceProfile",
		"/memos.api.InstanceService/GetInstanceSetting",
		"/memos.api.InstanceService/BatchGetInstanceSettings",
	}
	for _, method := range bootstrap {
		t.Run("bootstrap/"+method, func(t *testing.T) {
			assert.True(t, IsAuthBootstrapMethod(method), "expected %s to be reachable on a private instance", method)
		})
	}

	// Private mode never exposes these note or profile endpoints.
	gatedWhilePrivate := []string{
		"/memos.api.MemoService/ListMemos",
		"/memos.api.MemoService/GetMemo",
		"/memos.api.MemoService/GetMemoVersion",
		"/memos.api.MemoService/ListMemoVersions",
		"/memos.api.MemoService/ListRelatedMemos",
		"/memos.api.MemoService/ListMemoComments",
		"/memos.api.MemoService/ListMemoAttachments",
		"/memos.api.MemoService/ListMemoReactions",
		"/memos.api.MemoService/ListMemoRelations",
		"/memos.api.AttachmentService/GetAttachment",
		"/memos.api.UserService/GetUser",
	}
	for _, method := range gatedWhilePrivate {
		t.Run("gated/"+method, func(t *testing.T) {
			assert.False(t, IsAuthBootstrapMethod(method), "expected %s to be gated on a private instance", method)
		})
	}
}

// TestACLMethodsExist verifies every ACL entry names a real RPC, so a renamed
// or removed method cannot leave a stale public entry behind.
func TestACLMethodsExist(t *testing.T) {
	for _, methods := range []map[string]struct{}{PublicMethods, AuthBootstrapMethods} {
		for method := range methods {
			t.Run(method, func(t *testing.T) {
				name := protoreflect.FullName(strings.ReplaceAll(strings.TrimPrefix(method, "/"), "/", "."))
				descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(name)
				if assert.NoError(t, err, "%s does not name a registered RPC", method) {
					_, ok := descriptor.(protoreflect.MethodDescriptor)
					assert.True(t, ok, "%s is not an RPC method", method)
				}
			})
		}
	}
}
