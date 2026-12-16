import javax.crypto.Cipher;

public class Cipher1 {
    public Cipher weak() throws Exception {
        return Cipher.getInstance("DES/ECB/PKCS5Padding");
    }
    public Cipher strong() throws Exception {
        return Cipher.getInstance("AES/GCM/NoPadding");
    }
}
