use std::borrow::Cow;
use std::sync::Arc;

use gpui_kit::component::Icon;
use gpui_kit::{assets::Assets, AssetSource, Image, Result, SharedString};

gpui_kit::assets::icon_assets!(ClipboardIcons, [Trash]);

pub(crate) const LOGO: &str = "images/ecopaste-logo.png";
pub(crate) const HISTORY: &str = "icons/lets-widget.svg";
pub(crate) const FAVORITES: &str = "icons/lets-star.svg";
pub(crate) const TEXT: &str = "icons/lets-file-dock.svg";
pub(crate) const IMAGES: &str = "icons/lets-img-box.svg";
pub(crate) const FILES: &str = "icons/lets-folder-file-alt.svg";
pub(crate) const WINDOW_PIN: &str = "icons/lets-pin.svg";
pub(crate) const RECORD_PIN: &str = "icons/ph-push-pin-bold.svg";

const ECOPASTE_ASSETS: [(&str, &[u8]); 8] = [
    (LOGO, include_bytes!("../../../assets/icons/logo.png")),
    (
        HISTORY,
        include_bytes!("../../../assets/icons/lets-widget.svg"),
    ),
    (
        FAVORITES,
        include_bytes!("../../../assets/icons/lets-star.svg"),
    ),
    (
        TEXT,
        include_bytes!("../../../assets/icons/lets-file-dock.svg"),
    ),
    (
        IMAGES,
        include_bytes!("../../../assets/icons/lets-img-box.svg"),
    ),
    (
        FILES,
        include_bytes!("../../../assets/icons/lets-folder-file-alt.svg"),
    ),
    (
        WINDOW_PIN,
        include_bytes!("../../../assets/icons/lets-pin.svg"),
    ),
    (
        RECORD_PIN,
        include_bytes!("../../../assets/icons/ph-push-pin-bold.svg"),
    ),
];

pub(crate) fn ecopaste_icon(path: &'static str) -> Icon {
    Icon::empty().path(path)
}

pub struct EmbeddedAssets;

impl AssetSource for EmbeddedAssets {
    fn load(&self, path: &str) -> Result<Option<Cow<'static, [u8]>>> {
        if let Some((_, bytes)) = ECOPASTE_ASSETS.iter().find(|(name, _)| *name == path) {
            return Ok(Some(Cow::Borrowed(bytes)));
        }
        match ClipboardIcons.load(path)? {
            Some(icon) => Ok(Some(icon)),
            None => Assets.load(path),
        }
    }

    fn list(&self, path: &str) -> Result<Vec<SharedString>> {
        let mut entries = Assets.list(path)?;
        for icon in ClipboardIcons.list(path)? {
            if !entries.contains(&icon) {
                entries.push(icon);
            }
        }
        entries.extend(
            ECOPASTE_ASSETS
                .iter()
                .filter(|(name, _)| name.starts_with(path))
                .map(|(name, _)| SharedString::from(*name)),
        );
        Ok(entries)
    }
}

#[cfg(target_os = "windows")]
pub(crate) fn load_source_icon(path: &str) -> Option<Arc<Image>> {
    use std::path::{Component, Path, Prefix};

    use image::{codecs::png::PngEncoder, ColorType, ImageEncoder, ImageFormat};

    let path = Path::new(path);
    let Some(Component::Prefix(prefix)) = path.components().next() else {
        return None;
    };
    if !path.is_absolute() || !matches!(prefix.kind(), Prefix::Disk(_) | Prefix::VerbatimDisk(_)) {
        return None;
    }
    let icon = file_icon_provider::get_file_icon(path, 32).ok()?;
    let mut png = Vec::new();
    PngEncoder::new(&mut png)
        .write_image(
            &icon.pixels,
            icon.width,
            icon.height,
            ColorType::Rgba8.into(),
        )
        .ok()?;
    Some(Arc::new(Image::from_bytes(ImageFormat::Png, png)))
}

#[cfg(not(target_os = "windows"))]
pub(crate) fn load_source_icon(_path: &str) -> Option<Arc<Image>> {
    None
}
