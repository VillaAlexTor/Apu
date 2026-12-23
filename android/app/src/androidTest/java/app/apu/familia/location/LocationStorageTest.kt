package app.apu.familia.location

import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.util.UUID
import kotlinx.coroutines.runBlocking
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class LocationStorageTest {
    @Test fun encryptedQueueSurvivesReopenExpiresAndClears() = runBlocking {
        val queue = Queue(ApplicationProvider.getApplicationContext())
        val consent = UUID.randomUUID().toString()
        val body = "synthetic-payload".encodeToByteArray()
        try {
            queue.append(consent, 1000, body)
            val first = checkNotNull(queue.next(consent, 1100))
            assertArrayEquals(body, first.second)
            val reopened = Queue(ApplicationProvider.getApplicationContext())
            val again = checkNotNull(reopened.next(consent, 1101))
            assertEquals(first.first, again.first)
            queue.remove(again.first)
            assertNull(queue.next(consent, 1120))
            queue.append(consent, 2000, body)
            assertNull(queue.next(consent, 3602000))
            queue.append(consent, 3602100, body)
            assertNull(queue.next(consent, 1000))
            queue.append(consent, 3602200, body)
        } finally {
            queue.erase(consent)
        }
        assertNull(queue.next(consent, 3602200))
    }
}
