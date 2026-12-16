; Bellu code graph: Python. Written for this project.

; ---- definitions ----
(function_definition name: (identifier) @name) @def.function
(class_definition name: (identifier) @name) @def.class

; ---- imports ----
(import_statement name: (dotted_name) @import.path) @import
(import_statement
  name: (aliased_import
    name: (dotted_name) @import.path
    alias: (identifier) @import.alias)) @import
(import_from_statement
  module_name: [(dotted_name) (relative_import)] @import.path
  name: (dotted_name) @import.name) @import
(import_from_statement
  module_name: [(dotted_name) (relative_import)] @import.path
  name: (aliased_import
    name: (dotted_name) @import.name
    alias: (identifier) @import.alias)) @import

; ---- calls ----
(call function: (identifier) @call.name)
(call
  function: (attribute
    object: (_) @call.recv
    attribute: (identifier) @call.name))

; ---- heritage ----
(class_definition
  superclasses: (argument_list
    [(identifier) @inherits.name
     (attribute attribute: (identifier) @inherits.name)]))
