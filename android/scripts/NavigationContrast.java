import java.awt.image.BufferedImage;
import java.io.File;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import javax.imageio.ImageIO;

/**
 * Offline check for the lab emulator's three-button navigation bar on solid
 * backgrounds. No device access. Use original PNGs, never scaled thumbnails.
 * java scripts/NavigationContrast.java bottom 60 pause.png ...
 */
public final class NavigationContrast {
    private static final double MINIMUM = 3.0;
    private enum Edge { BOTTOM, LEFT, RIGHT }

    private static double channel(int n) {
        double value = (n & 255) / 255.0;
        return value <= 0.04045 ? value / 12.92 : Math.pow((value + 0.055) / 1.055, 2.4);
    }

    private static double luminance(int rgb) {
        return 0.2126 * channel(rgb >> 16) + 0.7152 * channel(rgb >> 8) + 0.0722 * channel(rgb);
    }

    private static double ratio(int a, int b) {
        double first = luminance(a) + 0.05, second = luminance(b) + 0.05;
        return Math.max(first, second) / Math.min(first, second);
    }

    private static int dominant(Map<Integer, Integer> counts) {
        return counts.entrySet().stream().max(Map.Entry.comparingByValue()).orElseThrow().getKey();
    }

    // Each third should contain one key. Use the most common solid fill,
    // excluding the background, so a bright edge pixel cannot pass the test.
    private static double measure(BufferedImage image, Edge edge, int size, int key) {
        int width = image.getWidth(), height = image.getHeight();
        int length = edge == Edge.BOTTOM ? width : height;
        if (size < 12 || size > Math.min(width, height) / 3) {
            throw new IllegalArgumentException("Invalid bar size");
        }
        int start = length * key / 3, end = length * (key + 1) / 3;
        int inset = size / 6;
        var colors = new HashMap<Integer, Integer>();
        for (int p = start; p < end; p++) {
            for (int d = inset; d < size - inset; d++) {
                int x = switch (edge) {
                    case BOTTOM -> p;
                    case LEFT -> d;
                    case RIGHT -> width - 1 - d;
                };
                int y = edge == Edge.BOTTOM ? height - 1 - d : p;
                int rgb = image.getRGB(x, y);
                if ((rgb >>> 24) != 255) throw new IllegalArgumentException("Expected an opaque PNG");
                colors.merge(rgb, 1, Integer::sum);
            }
        }
        int background = dominant(colors);
        if (colors.remove(background) < (end - start) * (size - 2 * inset) * 0.70) {
            throw new IllegalArgumentException("Expected a solid three-button bar");
        }
        if (colors.isEmpty()) return 1;
        int ink = dominant(colors);
        if (colors.get(ink) < Math.max(6, size * size / 100)) return 1;
        return ratio(background, ink);
    }

    private static boolean verify(String name, BufferedImage image, Edge edge, int size) {
        boolean ok = true;
        System.out.print(name);
        for (int key = 0; key < 3; key++) {
            double value = measure(image, edge, size, key);
            System.out.printf(Locale.ROOT, "  %.2f:1", value);
            if (value < MINIMUM) ok = false;
        }
        System.out.println(ok ? "  OK" : "  FAIL");
        return ok;
    }

    private static void selfTest() {
        if (Math.abs(ratio(0, 0xffffff) - 21) > 1e-9 ||
            Math.abs(ratio(0xc4c6d0, 0xf0eff6) - 1.49) > 0.03) throw new AssertionError("luminance");
        for (Edge edge : Edge.values()) {
            var sample = new BufferedImage(180, 180, BufferedImage.TYPE_INT_RGB);
            for (int p = 20; p < 160; p++) {
                if (p % 60 >= 40 || p % 60 < 20) continue;
                for (int d = 6; d < 18; d++) {
                    int x = edge == Edge.BOTTOM ? p : edge == Edge.LEFT ? d : 179 - d;
                    int y = edge == Edge.BOTTOM ? 179 - d : p;
                    sample.setRGB(x, y, p < 60 ? 0xffffff : p < 120 ? 0x303030 : 0);
                }
            }
            if (measure(sample, edge, 24, 0) < 20 || measure(sample, edge, 24, 1) >= MINIMUM ||
                measure(sample, edge, 24, 2) != 1) throw new AssertionError(edge);
        }
        System.out.println("Verified contrast, low-contrast and missing keys on all three edges.");
    }

    public static void main(String[] args) throws Exception {
        if (args.length == 1 && args[0].equals("--self-test")) {
            selfTest();
            return;
        }
        if (args.length < 3) throw new IllegalArgumentException("bottom|left|right pixels image.png ...");
        Edge edge = Edge.valueOf(args[0].toUpperCase(Locale.ROOT));
        int size = Integer.parseInt(args[1]);
        boolean passed = true;
        for (int i = 2; i < args.length; i++) {
            File file = new File(args[i]);
            BufferedImage image = ImageIO.read(file);
            if (image == null) throw new IllegalArgumentException("Unreadable screenshot");
            passed &= verify(file.getName(), image, edge, size);
        }
        if (!passed) System.exit(1);
    }
}
