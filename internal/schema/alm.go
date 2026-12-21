package schema

// ALMSchema extends the core schema with first-class allocation hierarchy
// columns (REQ-MONO-078d). parent_id records SPEC-HIERARCHY; allocation_level
// is SYSTEM, SUBSYSTEM, SOFTWARE, or TEST.
var ALMSchema = CoreSchema.Extend("alm", []Column{
	{Name: "parent_id", Type: TypeString, Description: "Parent requirement ID from SPEC-HIERARCHY allocation"},
	{Name: "allocation_level", Type: TypeEnum, EnumValues: []string{"SYSTEM", "SUBSYSTEM", "SOFTWARE", "TEST"}, Description: "Allocation tier: SYSTEM, SUBSYSTEM, SOFTWARE, or TEST"},
})

func init() {
	ALMSchema.Description = "RTMX ALM schema with parent_id and allocation_level"
	Register(ALMSchema)
}
