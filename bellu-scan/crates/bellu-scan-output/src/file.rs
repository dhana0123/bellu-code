use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};

use crate::OutputError;

/// Writes `contents` to `<path>.tmp`, syncs, then renames over `path`, so a
/// reader never sees a partial document. The temporary file is removed on
/// failure. Errors name `path` (Requirement 1.7–1.8).
pub fn write_file(path: &Path, contents: &str) -> Result<(), OutputError> {
    let mut tmp_name = path.as_os_str().to_owned();
    tmp_name.push(".tmp");
    let tmp = PathBuf::from(tmp_name);
    let result = (|| {
        let mut f = fs::File::create(&tmp)?;
        f.write_all(contents.as_bytes())?;
        f.sync_all()?;
        drop(f);
        fs::rename(&tmp, path)
    })();
    result.map_err(|source| {
        let _ = fs::remove_file(&tmp);
        OutputError::File {
            path: path.to_owned(),
            source,
        }
    })
}
