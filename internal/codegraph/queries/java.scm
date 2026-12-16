; Bellu code graph: Java. Written for this project.

; ---- definitions ----
(class_declaration name: (identifier) @name) @def.class
(enum_declaration name: (identifier) @name) @def.class
(record_declaration name: (identifier) @name) @def.class
(interface_declaration name: (identifier) @name) @def.interface
(annotation_type_declaration name: (identifier) @name) @def.interface
(method_declaration name: (identifier) @name) @def.method
(constructor_declaration name: (identifier) @name) @def.method

; ---- imports ----
(import_declaration
  (scoped_identifier
    scope: (_) @import.path
    name: (identifier) @import.name)) @import

; ---- calls ----
(method_invocation name: (identifier) @call.name)
(method_invocation
  object: (_) @call.recv
  name: (identifier) @call.name)
(object_creation_expression
  type: [(type_identifier) @call.name
         (scoped_type_identifier (type_identifier) @call.name)])

; ---- heritage ----
(class_declaration
  superclass: (superclass
    [(type_identifier) @inherits.name
     (generic_type (type_identifier) @inherits.name)]))
(class_declaration
  interfaces: (super_interfaces
    (type_list
      [(type_identifier) @implements.name
       (generic_type (type_identifier) @implements.name)])))
(enum_declaration
  interfaces: (super_interfaces
    (type_list
      [(type_identifier) @implements.name
       (generic_type (type_identifier) @implements.name)])))
(record_declaration
  interfaces: (super_interfaces
    (type_list
      [(type_identifier) @implements.name
       (generic_type (type_identifier) @implements.name)])))
(interface_declaration
  (extends_interfaces
    (type_list
      [(type_identifier) @inherits.name
       (generic_type (type_identifier) @inherits.name)])))
