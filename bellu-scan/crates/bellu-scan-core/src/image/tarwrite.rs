//! The few tar writing helpers the registry client needs to assemble an OCI
//! layout archive from downloaded blobs (task 21.48). Regular files with a
//! short name only; the archive is read back by this crate's own reader.
use std::io;

/// Tar block size.
pub const BLOCK: usize = 512;
/// The end-of-archive marker: two zero blocks.
pub const END: [u8; 2 * BLOCK] = [0u8; 2 * BLOCK];

/// The header of a regular file `name` of `size` bytes. `name` is at most 100
/// bytes of ASCII without control characters; `size` is below 8 GiB.
pub fn header(name: &str, size: u64) -> io::Result<[u8; BLOCK]> {
    let bad = |m: &str| io::Error::new(io::ErrorKind::InvalidInput, m.to_owned());
    if name.is_empty() || name.len() > 100 || !name.bytes().all(|b| (0x20..0x7f).contains(&b)) {
        return Err(bad("tar entry name is not usable"));
    }
    if size >= 1 << 33 {
        return Err(bad("tar entry is too large"));
    }
    let mut b = [0u8; BLOCK];
    b[..name.len()].copy_from_slice(name.as_bytes());
    b[100..108].copy_from_slice(b"0000644\0");
    b[108..116].copy_from_slice(b"0000000\0");
    b[116..124].copy_from_slice(b"0000000\0");
    b[124..136].copy_from_slice(format!("{size:011o}\0").as_bytes());
    b[136..148].copy_from_slice(b"00000000000\0");
    b[148..156].copy_from_slice(b"        ");
    b[156] = b'0';
    b[257..263].copy_from_slice(b"ustar\0");
    b[263..265].copy_from_slice(b"00");
    let sum: u32 = b.iter().map(|&x| u32::from(x)).sum();
    b[148..156].copy_from_slice(format!("{sum:06o}\0 ").as_bytes());
    Ok(b)
}

/// Zero bytes that pad `size` bytes of data to a whole block.
pub fn padding(size: u64) -> usize {
    let r = (size % BLOCK as u64) as usize;
    if r == 0 { 0 } else { BLOCK - r }
}
