package org.github.tess1o.geopulse.geocoding.proxy;

import java.io.DataInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * A minimal SOCKS5 proxy for tests. It records every CONNECT request exactly as the client sent it
 * (address type, destination host, user) and relays the connection to 127.0.0.1 on the requested port, so
 * hostnames that only exist for the test (for example {@code *.invalid}) reach a local fake server. A client
 * that resolved the hostname itself would fail before ever reaching this proxy.
 */
public final class RecordingSocksServer implements AutoCloseable {

    public record Connect(int version, String addressType, String host, int port, String user) {
    }

    private final ServerSocket serverSocket;
    private final ExecutorService executor = Executors.newCachedThreadPool();
    private final List<Connect> connects = new CopyOnWriteArrayList<>();
    private volatile String requiredUser;
    private volatile String requiredPassword;

    public RecordingSocksServer() throws IOException {
        serverSocket = new ServerSocket(0, 50, InetAddress.getLoopbackAddress());
        executor.submit(this::acceptLoop);
    }

    public int port() {
        return serverSocket.getLocalPort();
    }

    public List<Connect> connects() {
        return List.copyOf(connects);
    }

    /** Require SOCKS5 username/password authentication; {@code null} accepts unauthenticated clients. */
    public void requireCredentials(String user, String password) {
        this.requiredUser = user;
        this.requiredPassword = password;
    }

    public void reset() {
        connects.clear();
        requireCredentials(null, null);
    }

    private void acceptLoop() {
        while (!serverSocket.isClosed()) {
            try {
                Socket client = serverSocket.accept();
                executor.submit(() -> handle(client));
            } catch (IOException e) {
                return;
            }
        }
    }

    private void handle(Socket client) {
        try (client) {
            DataInputStream in = new DataInputStream(client.getInputStream());
            OutputStream out = client.getOutputStream();
            Connect connect = in.readUnsignedByte() == 5 ? socks5(in, out) : null;
            if (connect == null) {
                return;
            }
            connects.add(connect);
            try (Socket target = new Socket()) {
                target.connect(new InetSocketAddress(InetAddress.getLoopbackAddress(), connect.port()), 5000);
                out.write(new byte[]{5, 0, 0, 1, 0, 0, 0, 0, 0, 0});
                out.flush();
                relay(client, target);
            } catch (IOException e) {
                out.write(new byte[]{5, 5, 0, 1, 0, 0, 0, 0, 0, 0});
            }
        } catch (IOException ignored) {
            // The client went away; nothing to record.
        }
    }

    private Connect socks5(DataInputStream in, OutputStream out) throws IOException {
        int methodCount = in.readUnsignedByte();
        byte[] methods = in.readNBytes(methodCount);
        String user = null;
        if (requiredUser != null) {
            if (!contains(methods, 2)) {
                out.write(new byte[]{5, (byte) 0xFF});
                return null;
            }
            out.write(new byte[]{5, 2});
            in.readUnsignedByte(); // auth sub-negotiation version
            user = new String(in.readNBytes(in.readUnsignedByte()), StandardCharsets.UTF_8);
            String password = new String(in.readNBytes(in.readUnsignedByte()), StandardCharsets.UTF_8);
            boolean accepted = requiredUser.equals(user) && requiredPassword.equals(password);
            out.write(new byte[]{1, (byte) (accepted ? 0 : 1)});
            if (!accepted) {
                return null;
            }
        } else {
            out.write(new byte[]{5, 0});
        }

        in.readUnsignedByte(); // version
        in.readUnsignedByte(); // command (CONNECT)
        in.readUnsignedByte(); // reserved
        int addressType = in.readUnsignedByte();
        String type;
        String host;
        switch (addressType) {
            case 1 -> {
                type = "IPV4";
                host = InetAddress.getByAddress(in.readNBytes(4)).getHostAddress();
            }
            case 3 -> {
                type = "DOMAIN";
                host = new String(in.readNBytes(in.readUnsignedByte()), StandardCharsets.US_ASCII);
            }
            case 4 -> {
                type = "IPV6";
                host = InetAddress.getByAddress(in.readNBytes(16)).getHostAddress();
            }
            default -> {
                return null;
            }
        }
        int port = in.readUnsignedShort();
        return new Connect(5, type, host, port, user);
    }

    private static boolean contains(byte[] values, int wanted) {
        for (byte value : values) {
            if (value == wanted) {
                return true;
            }
        }
        return false;
    }

    private void relay(Socket client, Socket target) throws IOException {
        var upstream = executor.submit(() -> copy(client.getInputStream(), target.getOutputStream(), target));
        copy(target.getInputStream(), client.getOutputStream(), client);
        upstream.cancel(true);
    }

    private static Void copy(InputStream from, OutputStream to, Socket toSocket) {
        try {
            from.transferTo(to);
            toSocket.shutdownOutput();
        } catch (IOException ignored) {
            // Either side closed the connection.
        }
        return null;
    }

    @Override
    public void close() throws IOException {
        serverSocket.close();
        executor.shutdownNow();
    }
}
