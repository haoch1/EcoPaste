//! Multilingual search analyzer designed for fast, zero-LIKE-fallback desktop search.
//!
//! Produces space-delimited tokens optimized for SQLite FTS5 `unicode61`:
//! - ASCII / alphanumeric terms (lowercased, preserving identifier segments)
//! - CJK unigrams AND bigrams (enables instant 1-char & 2-char Chinese/Japanese/Korean lookup)
//! - Full Hanyu Pinyin and Pinyin initials (e.g. "剪贴板" -> "jiantieban", "jtb", "jian", "tie", "ban")

use std::collections::HashSet;

use ecopaste_core_model::{ClipboardItem, CoreResult, SearchPage, SearchQuery};
use pinyin::ToPinyin;

/// Pluggable search engine boundary (implemented by SQLite FTS5 by default,
/// replaceable with Tantivy or hybrid vector search without changing callers).
pub trait SearchEngine: Send + Sync {
    fn search(&self, query: &SearchQuery) -> CoreResult<SearchPage>;
}

/// Pre-computed search index fields stored alongside an item in FTS5.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SearchDocument {
    pub content_tokens: String,
    pub pinyin_tokens: String,
    pub meta_tokens: String,
}

/// Build an FTS5-ready tokenized document from a `ClipboardItem`.
pub fn analyze_item(item: &ClipboardItem) -> SearchDocument {
    let mut primary_sources = Vec::new();
    if let Some(text) = item.plain_text.as_deref() {
        primary_sources.push(text);
    } else if !item.preview_text.is_empty() {
        primary_sources.push(item.preview_text.as_str());
    }
    if let Some(ocr) = item.ocr_text.as_deref() {
        primary_sources.push(ocr);
    }
    for path in &item.file_paths {
        primary_sources.push(path.as_str());
    }
    let primary_joined = primary_sources.join("\n");

    let mut meta_sources = Vec::new();
    if let Some(note) = item.note.as_deref() {
        meta_sources.push(note);
    }
    if let Some(app) = item.source_app.as_ref() {
        meta_sources.push(app.name.as_str());
        meta_sources.push(app.app_id.as_str());
    }
    let meta_joined = meta_sources.join(" ");

    let content_tokens = tokenize_text(&primary_joined);
    let meta_tokens = tokenize_text(&meta_joined);
    let pinyin_tokens = extract_pinyin_tokens(&format!("{primary_joined} {meta_joined}"));

    SearchDocument {
        content_tokens,
        pinyin_tokens,
        meta_tokens,
    }
}

/// Tokenize arbitrary text into lowercased ASCII terms + CJK unigrams & bigrams.
pub fn tokenize_text(input: &str) -> String {
    // Cap indexing budget per item so gigantic 5MB text pastes stay fast and lean.
    let bounded: String = input.chars().take(16_384).collect();
    let mut tokens: Vec<String> = Vec::new();
    let mut seen: HashSet<String> = HashSet::new();

    let mut push_unique = |tok: String| {
        if !tok.is_empty() && seen.insert(tok.clone()) {
            tokens.push(tok);
        }
    };

    let mut ascii_buf = String::new();
    let mut cjk_run: Vec<char> = Vec::new();

    let flush_ascii = |buf: &mut String, push: &mut dyn FnMut(String)| {
        if !buf.is_empty() {
            push(std::mem::take(buf));
        }
    };

    let flush_cjk = |run: &mut Vec<char>, push: &mut dyn FnMut(String)| {
        if run.is_empty() {
            return;
        }
        // Unigrams
        for &ch in run.iter() {
            push(ch.to_string());
        }
        // Bigrams for high-precision multi-char CJK matching
        for win in run.windows(2) {
            let mut bi = String::with_capacity(8);
            bi.push(win[0]);
            bi.push(win[1]);
            push(bi);
        }
        run.clear();
    };

    for ch in bounded.chars() {
        if is_cjk(ch) {
            flush_ascii(&mut ascii_buf, &mut push_unique);
            cjk_run.push(ch);
        } else if ch.is_alphanumeric() {
            flush_cjk(&mut cjk_run, &mut push_unique);
            for lower in ch.to_lowercase() {
                ascii_buf.push(lower);
            }
        } else {
            flush_ascii(&mut ascii_buf, &mut push_unique);
            flush_cjk(&mut cjk_run, &mut push_unique);
        }
    }

    flush_ascii(&mut ascii_buf, &mut push_unique);
    flush_cjk(&mut cjk_run, &mut push_unique);

    tokens.join(" ")
}

/// Extract Hanyu Pinyin full spellings and acronym initials for contiguous Han runs,
/// emitting sliding-window prefixes from each position so mid-sentence pinyin and acronym
/// queries (e.g. `jiantieban` or `jtb` inside `跨平台剪贴板工具`) match via FTS5 prefix index.
pub fn extract_pinyin_tokens(input: &str) -> String {
    let bounded: String = input.chars().take(1_024).collect();
    let mut tokens: Vec<String> = Vec::new();
    let mut seen: HashSet<String> = HashSet::new();

    let mut push_unique = |tok: String| {
        if !tok.is_empty() && seen.insert(tok.clone()) {
            tokens.push(tok);
        }
    };

    let mut run_syllables: Vec<&'static str> = Vec::new();

    let flush_run = |syllables: &mut Vec<&'static str>, push: &mut dyn FnMut(String)| {
        if syllables.is_empty() {
            return;
        }
        const MAX_WINDOW: usize = 10;
        let len = syllables.len();
        for start in 0..len {
            push(syllables[start].to_string());
            let end = (start + MAX_WINDOW).min(len);
            if end - start >= 2 {
                let mut full = String::new();
                let mut initials = String::new();
                for &syl in &syllables[start..end] {
                    full.push_str(syl);
                    if let Some(first) = syl.chars().next() {
                        initials.push(first);
                    }
                }
                push(full);
                push(initials);
            }
        }
        syllables.clear();
    };

    for ch in bounded.chars() {
        if let Some(py) = ch.to_pinyin() {
            run_syllables.push(py.plain());
            if run_syllables.len() >= 64 {
                flush_run(&mut run_syllables, &mut push_unique);
            }
        } else {
            flush_run(&mut run_syllables, &mut push_unique);
        }
    }
    flush_run(&mut run_syllables, &mut push_unique);

    tokens.join(" ")
}

/// Convert raw user search keyword into a safe SQLite FTS5 `MATCH` expression.
/// Returns `None` if the keyword contains no searchable tokens.
pub fn build_fts_query(raw_keyword: &str) -> Option<String> {
    let trimmed = raw_keyword.trim();
    if trimmed.is_empty() {
        return None;
    }

    let mut clauses: Vec<String> = Vec::new();
    for segment in trimmed.split_whitespace() {
        let mut ascii_buf = String::new();
        let mut cjk_run: Vec<char> = Vec::new();

        let flush_ascii = |buf: &mut String, out: &mut Vec<String>| {
            if !buf.is_empty() {
                let tok = std::mem::take(buf);
                out.push(format!("\"{}\"*", escape_fts_token(&tok)));
            }
        };

        let flush_cjk = |run: &mut Vec<char>, out: &mut Vec<String>| {
            if run.is_empty() {
                return;
            }
            if run.len() == 1 {
                out.push(format!("\"{}\"", escape_fts_token(&run[0].to_string())));
            } else {
                for win in run.windows(2) {
                    let bi: String = win.iter().collect();
                    out.push(format!("\"{}\"", escape_fts_token(&bi)));
                }
            }
            run.clear();
        };

        for ch in segment.chars() {
            if is_cjk(ch) {
                flush_ascii(&mut ascii_buf, &mut clauses);
                cjk_run.push(ch);
            } else if ch.is_alphanumeric() {
                flush_cjk(&mut cjk_run, &mut clauses);
                for lower in ch.to_lowercase() {
                    ascii_buf.push(lower);
                }
            } else {
                flush_ascii(&mut ascii_buf, &mut clauses);
                flush_cjk(&mut cjk_run, &mut clauses);
            }
        }
        flush_ascii(&mut ascii_buf, &mut clauses);
        flush_cjk(&mut cjk_run, &mut clauses);
    }

    if clauses.is_empty() {
        None
    } else {
        Some(clauses.join(" AND "))
    }
}

fn escape_fts_token(token: &str) -> String {
    token.replace('"', "\"\"")
}

fn is_cjk(ch: char) -> bool {
    matches!(
        ch as u32,
        0x4E00..=0x9FFF
            | 0x3400..=0x4DBF
            | 0xF900..=0xFAFF
            | 0x3040..=0x30FF
            | 0xAC00..=0xD7AF
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tokenize_cjk_produces_unigrams_and_bigrams() {
        let tokens = tokenize_text("剪贴板Rust");
        assert!(tokens.contains("剪"));
        assert!(tokens.contains("贴"));
        assert!(tokens.contains("板"));
        assert!(tokens.contains("剪贴"));
        assert!(tokens.contains("贴板"));
        assert!(tokens.contains("rust"));
    }

    #[test]
    fn extract_pinyin_produces_full_and_initials() {
        let py = extract_pinyin_tokens("剪贴板");
        assert!(py.contains("jiantieban"));
        assert!(py.contains("jtb"));
        assert!(py.contains("jian"));
    }

    #[test]
    fn build_fts_query_handles_single_cjk_and_mixed_terms() {
        assert_eq!(build_fts_query("剪").as_deref(), Some("\"剪\""));
        assert_eq!(
            build_fts_query("剪贴板 rust").as_deref(),
            Some("\"剪贴\" AND \"贴板\" AND \"rust\"*")
        );
        assert_eq!(build_fts_query("   "), None);
    }
}
