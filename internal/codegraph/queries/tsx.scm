; Bellu code graph: TypeScript with JSX (same node names as typescript.scm). Written for this project.

; ---- definitions ----
(function_declaration name: (identifier) @name) @def.function
(generator_function_declaration name: (identifier) @name) @def.function
(class_declaration name: (type_identifier) @name) @def.class
(abstract_class_declaration name: (type_identifier) @name) @def.class
(interface_declaration name: (type_identifier) @name) @def.interface
(type_alias_declaration name: (type_identifier) @name) @def.type
(enum_declaration name: (identifier) @name) @def.class
(method_definition name: [(property_identifier) (private_property_identifier)] @name) @def.method
(variable_declarator
  name: (identifier) @name
  value: [(arrow_function) (function_expression)]) @def.function
(public_field_definition
  name: [(property_identifier) (private_property_identifier)] @name
  value: [(arrow_function) (function_expression)]) @def.method

; ---- imports ----
(import_statement
  (import_clause (identifier) @import.alias)
  source: (string (string_fragment) @import.path)) @import
(import_statement
  (import_clause
    (named_imports
      (import_specifier
        name: (identifier) @import.name
        alias: (identifier)? @import.alias)))
  source: (string (string_fragment) @import.path)) @import
(import_statement
  (import_clause (namespace_import (identifier) @import.alias))
  source: (string (string_fragment) @import.path)) @import
(import_statement
  source: (string (string_fragment) @import.path)) @import
; const x = require("m")
(call_expression
  function: (identifier) @_req
  arguments: (arguments (string (string_fragment) @import.path))
  (#eq? @_req "require")) @import

; ---- calls ----
(call_expression function: (identifier) @call.name)
(call_expression
  function: (member_expression
    object: (_) @call.recv
    property: (property_identifier) @call.name))
(new_expression constructor: (identifier) @call.name)

; ---- heritage ----
(class_declaration
  (class_heritage
    (extends_clause value: (identifier) @inherits.name)))
(class_declaration
  (class_heritage
    (extends_clause value: (member_expression property: (property_identifier) @inherits.name))))
(class_declaration
  (class_heritage
    (implements_clause [(type_identifier) @implements.name
                        (generic_type name: (type_identifier) @implements.name)])))
(abstract_class_declaration
  (class_heritage
    (extends_clause value: (identifier) @inherits.name)))
(abstract_class_declaration
  (class_heritage
    (implements_clause [(type_identifier) @implements.name
                        (generic_type name: (type_identifier) @implements.name)])))
(interface_declaration
  (extends_type_clause
    [(type_identifier) @inherits.name
     (generic_type name: (type_identifier) @inherits.name)]))
