package api

import (
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/robpatriot/nommie/internal/apierror"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// maxRequestDepth bounds how deep a request is searched.
const maxRequestDepth = 8

// FieldParam is the parameter of a validation error that names the field at
// fault.
const FieldParam = "field"

// checkRequest refuses a request in which a value that must be chosen was
// not. In protobuf an unset enum reads as its zero value, which every enum
// of the API keeps for "unspecified", so that a missing choice can never be
// taken for a real one. A number the enum does not define is refused too.
//
// It looks at every enum the request could hold, at any depth, so a new call
// is covered without a line being written for it. The one exception is an
// enum in a oneof that is not the member set: choosing another member is
// choosing none of it. Which member, if any, a call needs is its own to
// check. SetSetting needs the exception, and no other shape of its request
// avoids it: optional fields would need one too, and an enum wrapped in a
// message of its own is still found, since an absent message is searched.
func checkRequest(request any) error {
	message, ok := request.(proto.Message)
	if !ok {
		return nil
	}
	if field := unspecified(message.ProtoReflect(), "", 0); field != "" {
		return apierror.New(nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, FieldParam, field)
	}
	return nil
}

// unspecified returns the path of the first enum in the message that is
// unset or undefined, or "" if every one is a real choice. A message that is
// absent is searched as an empty one: what it would hold is missing.
func unspecified(message protoreflect.Message, prefix string, depth int) string {
	// An absent message is searched too, so a message that could hold itself
	// would be searched without end. No request is nested nearly this deep.
	if depth > maxRequestDepth {
		return ""
	}
	fields := message.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		path := prefix + string(field.Name())
		switch {
		case field.IsMap():
			// No request holds a map.
		case field.IsList():
			list := message.Get(field).List()
			for j := range list.Len() {
				if found := unspecifiedValue(field, list.Get(j), path, depth); found != "" {
					return found
				}
			}
		case field.ContainingOneof() != nil && field.Kind() == protoreflect.EnumKind && !message.Has(field):
			// Another member of the oneof, or none, is set.
		default:
			if found := unspecifiedValue(field, message.Get(field), path, depth); found != "" {
				return found
			}
		}
	}
	return ""
}

func unspecifiedValue(field protoreflect.FieldDescriptor, value protoreflect.Value, path string, depth int) string {
	if field.Kind() == protoreflect.EnumKind {
		number := value.Enum()
		if number == 0 || field.Enum().Values().ByNumber(number) == nil {
			return path
		}
		return ""
	}
	if field.Message() != nil {
		return unspecified(value.Message(), path+".", depth+1)
	}
	return ""
}
