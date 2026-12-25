use serde::{
    Deserialize,
    de::{self, DeserializeSeed, MapAccess, SeqAccess, Visitor},
};
use std::{collections::HashSet, fmt};

enum JsonShape {
    Null,
    Bool,
    Number,
    String,
    Seq,
    Map,
}
impl<'de> Deserialize<'de> for JsonShape {
    fn deserialize<D: de::Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        d.deserialize_any(ShapeVisitor)
    }
}
struct ShapeVisitor;
impl<'de> Visitor<'de> for ShapeVisitor {
    type Value = JsonShape;
    fn expecting(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str("a JSON value")
    }
    fn visit_unit<E: de::Error>(self) -> Result<Self::Value, E> {
        Ok(JsonShape::Null)
    }
    fn visit_none<E: de::Error>(self) -> Result<Self::Value, E> {
        Ok(JsonShape::Null)
    }
    fn visit_bool<E: de::Error>(self, _: bool) -> Result<Self::Value, E> {
        Ok(JsonShape::Bool)
    }
    fn visit_i64<E: de::Error>(self, _: i64) -> Result<Self::Value, E> {
        Ok(JsonShape::Number)
    }
    fn visit_u64<E: de::Error>(self, _: u64) -> Result<Self::Value, E> {
        Ok(JsonShape::Number)
    }
    fn visit_f64<E: de::Error>(self, _: f64) -> Result<Self::Value, E> {
        Ok(JsonShape::Number)
    }
    fn visit_str<E: de::Error>(self, _: &str) -> Result<Self::Value, E> {
        Ok(JsonShape::String)
    }
    fn visit_string<E: de::Error>(self, _: String) -> Result<Self::Value, E> {
        Ok(JsonShape::String)
    }
    fn visit_seq<A: SeqAccess<'de>>(self, mut seq: A) -> Result<Self::Value, A::Error> {
        while seq.next_element::<JsonShape>()?.is_some() {}
        Ok(JsonShape::Seq)
    }
    fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Self::Value, A::Error> {
        let mut keys = HashSet::new();
        while let Some(key) = map.next_key::<String>()? {
            if !keys.insert(key) {
                return Err(de::Error::custom("duplicate JSON object key"));
            }
            map.next_value::<JsonShape>()?;
        }
        Ok(JsonShape::Map)
    }
}
struct ShapeSeed;
impl<'de> DeserializeSeed<'de> for ShapeSeed {
    type Value = JsonShape;
    fn deserialize<D: de::Deserializer<'de>>(self, d: D) -> Result<Self::Value, D::Error> {
        JsonShape::deserialize(d)
    }
}

pub fn decode<T: for<'de> Deserialize<'de>>(bytes: &[u8]) -> Result<T, serde_json::Error> {
    let mut shape = serde_json::Deserializer::from_slice(bytes);
    let _ = ShapeSeed.deserialize(&mut shape)?;
    shape.end()?;
    serde_json::from_slice(bytes)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct Sample {
        #[serde(rename = "value")]
        _value: String,
    }
    #[test]
    fn rejects_duplicates_unknown_members_and_bad_surrogates() {
        assert!(decode::<Sample>(br#"{"value":"a","value":"b"}"#).is_err());
        assert!(decode::<Sample>(br#"{"value":"a","extra":1}"#).is_err());
        assert!(decode::<Sample>(br#"{"value":"\uD800"}"#).is_err());
        assert!(decode::<Sample>(br#"{"value":1.0}"#).is_err());
        assert!(decode::<Sample>(b"{\xff}").is_err());
    }
}
