; Bellu code graph: Rust. Written for this project.

; ---- definitions ----
(function_item name: (identifier) @name) @def.function
(function_signature_item name: (identifier) @name) @def.function
(struct_item name: (type_identifier) @name) @def.class
(enum_item name: (type_identifier) @name) @def.class
(union_item name: (type_identifier) @name) @def.class
(trait_item name: (type_identifier) @name) @def.interface
(type_item name: (type_identifier) @name) @def.type

; impl blocks give their methods the type name as qualifier
(impl_item type: (type_identifier) @name) @scope
(impl_item type: (generic_type type: (type_identifier) @name)) @scope

; ---- imports ----
(use_declaration
  argument: (scoped_identifier
    path: (_) @import.path
    name: (identifier) @import.name)) @import
(use_declaration
  argument: (use_as_clause
    path: (scoped_identifier
      path: (_) @import.path
      name: (identifier) @import.name)
    alias: (identifier) @import.alias)) @import
(use_declaration
  argument: (scoped_use_list
    path: (_) @import.path
    list: (use_list [(identifier) @import.name
                     (use_as_clause path: (identifier) @import.name
                                    alias: (identifier) @import.alias)]))) @import
(use_declaration argument: (identifier) @import.path) @import
(mod_item name: (identifier) @import.path !body) @import

; ---- calls ----
(call_expression function: (identifier) @call.name)
(call_expression
  function: (field_expression
    value: (_) @call.recv
    field: (field_identifier) @call.name))
(call_expression
  function: (scoped_identifier
    path: (_) @call.recv
    name: (identifier) @call.name))
(call_expression
  function: (generic_function
    function: (identifier) @call.name))

; ---- heritage ----
; impl Trait for Type: the type implements the trait
(impl_item
  trait: [(type_identifier) @implements.name
          (generic_type type: (type_identifier) @implements.name)
          (scoped_type_identifier name: (type_identifier) @implements.name)])
; trait A: B + C
(trait_item
  bounds: (trait_bounds
    [(type_identifier) @inherits.name
     (generic_type type: (type_identifier) @inherits.name)]))
