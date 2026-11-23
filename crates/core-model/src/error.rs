use thiserror::Error;

#[derive(Debug, Error)]
pub enum CoreError {
    #[error("not found: {0}")]
    NotFound(String),

    #[error("the clipboard item has no plain text")]
    NoPlainText,

    #[error("the clipboard item has no available content")]
    NoClipboardContent,

    #[error("invalid input: {0}")]
    InvalidInput(String),

    #[error("storage error: {0}")]
    Storage(String),

    #[error("search error: {0}")]
    Search(String),

    #[error("crypto error: {0}")]
    Crypto(String),

    #[error("sync error: {0}")]
    Sync(String),

    #[error("platform error: {0}")]
    Platform(String),

    #[error("action error: {0}")]
    Action(String),

    #[error("io error: {0}")]
    Io(#[from] std::io::Error),

    #[error("serialization error: {0}")]
    Serialization(#[from] serde_json::Error),
}

pub type CoreResult<T> = Result<T, CoreError>;
