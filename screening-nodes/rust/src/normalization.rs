use unicode_normalization::UnicodeNormalization;

pub fn nfc_lower_root(value: &str) -> String {
    value
        .nfc()
        .collect::<String>()
        .to_lowercase()
        .nfc()
        .collect()
}

pub fn normalize(value: &str, mode: &str) -> Option<String> {
    match mode {
        "IDENTITY" => Some(value.to_owned()),
        "NFC_LOWER_ROOT" => Some(nfc_lower_root(value)),
        _ => None,
    }
}

pub fn permitted_listed_name(value: &str) -> bool {
    value
        .chars()
        .all(|ch| matches!(ch as u32, 0x20..=0x7e | 0xc0..=0xd6 | 0xd8..=0xf6 | 0xf8..=0xff))
}

pub fn target_projection(value: &str) -> String {
    if !permitted_listed_name(value) {
        return "-".to_owned();
    }
    let mut out = String::new();
    for (index, ch) in value.chars().enumerate() {
        if index != 0 {
            out.push(',');
        }
        use std::fmt::Write;
        let _ = write!(out, "{:X}", ch as u32);
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn decode_hex(encoded: &str) -> String {
        encoded
            .split(',')
            .filter(|part| !part.is_empty())
            .map(|part| {
                let scalar = u32::from_str_radix(part, 16).expect("valid vector hex");
                char::from_u32(scalar).expect("Unicode scalar")
            })
            .collect()
    }

    #[test]
    fn java_target_projection_vectors() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../../docs/conformance");
        let scalars = std::fs::read_to_string(root.join("m2.6-nfc-target-scalars.tsv")).unwrap();
        let mut expected = std::collections::HashMap::new();
        for line in scalars.lines() {
            let (input, projection) = line.split_once('\t').expect("scalar vector tab");
            expected.insert(decode_hex(input), projection.to_owned());
        }
        assert_eq!(expected.len(), 163);
        for scalar in 0..=0x10ffff {
            let Some(ch) = char::from_u32(scalar) else {
                continue;
            };
            let input = ch.to_string();
            let got = target_projection(&nfc_lower_root(&input));
            assert_eq!(
                got,
                expected.get(&input).map(String::as_str).unwrap_or("-"),
                "U+{scalar:04X}"
            );
        }

        let sequences =
            std::fs::read_to_string(root.join("m2.6-nfc-request-sequences.tsv")).unwrap();
        let mut count = 0;
        for line in sequences.lines() {
            let (input, projection) = line.split_once('\t').expect("sequence vector tab");
            assert_eq!(
                target_projection(&nfc_lower_root(&decode_hex(input))),
                projection,
                "sequence {count}"
            );
            count += 1;
        }
        assert_eq!(count, 28_862);
    }

    #[test]
    fn exact_identity_and_divergence_examples() {
        assert_eq!(normalize("東京🙂", "IDENTITY").unwrap(), "東京🙂");
        assert_eq!(nfc_lower_root("E\u{301}"), "é");
        assert_eq!(nfc_lower_root("Straße"), "straße");
        assert_ne!(nfc_lower_root("Straße"), nfc_lower_root("STRASSE"));
    }
}
