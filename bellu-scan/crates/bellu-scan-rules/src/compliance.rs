//! Compliance frameworks and control tags (Req 25).
//!
//! A Rego rule lists the controls it checks in `custom.compliance`, each as
//! `<framework>:<control-id>` (for example `PCI-DSS:6.5.1`). The tag goes to
//! every Finding of the rule unchanged.
use std::fmt;

/// A control framework a rule can map to.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum Framework {
    Cis,
    Nist80053,
    PciDss,
    Soc2,
}

impl Framework {
    /// Every framework, in the order of the `--compliance` help text.
    pub const ALL: [Framework; 4] = [
        Framework::Cis,
        Framework::Nist80053,
        Framework::PciDss,
        Framework::Soc2,
    ];

    /// The value of `--compliance`.
    pub fn flag_value(self) -> &'static str {
        match self {
            Framework::Cis => "cis",
            Framework::Nist80053 => "nist-800-53",
            Framework::PciDss => "pci-dss",
            Framework::Soc2 => "soc2",
        }
    }

    /// The prefix of a control tag.
    pub fn tag_prefix(self) -> &'static str {
        match self {
            Framework::Cis => "CIS",
            Framework::Nist80053 => "NIST-800-53",
            Framework::PciDss => "PCI-DSS",
            Framework::Soc2 => "SOC2",
        }
    }

    /// Parses a `--compliance` value; the match is exact and lowercase.
    pub fn parse_flag(value: &str) -> Option<Framework> {
        Framework::ALL.into_iter().find(|f| f.flag_value() == value)
    }

    /// The valid `--compliance` values, separated by commas.
    pub fn flag_values() -> String {
        Framework::ALL
            .iter()
            .map(|f| f.flag_value())
            .collect::<Vec<_>>()
            .join(", ")
    }

    /// Splits `PCI-DSS:6.5.1` into the framework and `6.5.1`.
    pub fn split_tag(tag: &str) -> Option<(Framework, &str)> {
        let (prefix, control) = tag.split_once(':')?;
        let f = Framework::ALL
            .into_iter()
            .find(|f| f.tag_prefix() == prefix)?;
        let ok = !control.is_empty()
            && control
                .chars()
                .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '_'));
        ok.then_some((f, control))
    }
}

impl fmt::Display for Framework {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.tag_prefix())
    }
}

/// Checks one `compliance` entry; the error text names the valid forms.
pub fn check_control_tag(tag: &str) -> Result<(), String> {
    if Framework::split_tag(tag).is_some() {
        return Ok(());
    }
    let prefixes: Vec<&str> = Framework::ALL.iter().map(|f| f.tag_prefix()).collect();
    Err(format!(
        "`{tag}` is not a control tag; use `<framework>:<control-id>` with a framework of {}",
        prefixes.join(", ")
    ))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn flag_values_are_exact() {
        assert_eq!(Framework::parse_flag("pci-dss"), Some(Framework::PciDss));
        assert_eq!(
            Framework::parse_flag("nist-800-53"),
            Some(Framework::Nist80053)
        );
        assert_eq!(Framework::parse_flag("PCI-DSS"), None);
        assert_eq!(Framework::parse_flag("hipaa"), None);
        assert_eq!(Framework::flag_values(), "cis, nist-800-53, pci-dss, soc2");
    }

    #[test]
    fn tags_split_into_framework_and_control() {
        assert_eq!(
            Framework::split_tag("PCI-DSS:6.5.1"),
            Some((Framework::PciDss, "6.5.1"))
        );
        assert_eq!(
            Framework::split_tag("CIS:K8S-5.2.1"),
            Some((Framework::Cis, "K8S-5.2.1"))
        );
        for bad in ["PCI-DSS:", "PCI-DSS", "HIPAA:164.312", "SOC2:CC6 1", ":1"] {
            assert_eq!(Framework::split_tag(bad), None, "{bad}");
            assert!(check_control_tag(bad).is_err(), "{bad}");
        }
    }
}
