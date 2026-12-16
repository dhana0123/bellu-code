; Bellu code graph: Go. Written for this project.
; Capture names: def.<kind> + name (+ recv), scope + name, import / import.*,
; call.name + call.recv, inherits.name, implements.name.

; ---- definitions ----
(function_declaration name: (identifier) @name) @def.function

(method_declaration
  receiver: (parameter_list
    (parameter_declaration
      type: [(type_identifier) @recv
             (pointer_type (type_identifier) @recv)
             (generic_type type: (type_identifier) @recv)
             (pointer_type (generic_type type: (type_identifier) @recv))]))
  name: (field_identifier) @name) @def.method

(type_spec name: (type_identifier) @name type: (struct_type)) @def.class
(type_spec name: (type_identifier) @name type: (interface_type)) @def.interface
(type_spec
  name: (type_identifier) @name
  type: [(type_identifier) (qualified_type) (pointer_type) (slice_type) (array_type)
         (map_type) (channel_type) (function_type) (generic_type)]) @def.type
(type_alias name: (type_identifier) @name) @def.type

; ---- imports ----
(import_spec
  name: (_)? @import.alias
  path: (interpreted_string_literal) @import.path) @import
(import_spec
  path: (raw_string_literal) @import.path) @import

; ---- calls ----
(call_expression function: (identifier) @call.name)
(call_expression
  function: (selector_expression
    operand: (_) @call.recv
    field: (field_identifier) @call.name))

; ---- heritage: embedded struct fields and embedded interfaces ----
(struct_type
  (field_declaration_list
    (field_declaration
      !name
      type: [(type_identifier) @inherits.name
             (pointer_type (type_identifier) @inherits.name)
             (qualified_type name: (type_identifier) @inherits.name)])))
(interface_type
  (type_elem [(type_identifier) @inherits.name
              (qualified_type name: (type_identifier) @inherits.name)]))
